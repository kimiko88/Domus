package com.domus.app.data.network

import okhttp3.OkHttpClient
import java.net.Socket
import java.net.URI
import java.security.KeyStore
import java.security.MessageDigest
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.SNIHostName
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLEngine
import javax.net.ssl.SSLSocket
import javax.net.ssl.TrustManagerFactory
import javax.net.ssl.X509ExtendedTrustManager
import javax.net.ssl.X509TrustManager

/**
 * Transport security policy for talking to a Domus hub.
 *
 * Rules (fail closed):
 * - No hardcoded hub address anywhere: an endpoint exists only if the user
 *   typed/confirmed it or it was saved after a confirmed pairing.
 * - Credentials and bearer tokens only travel over HTTPS/WSS. Cleartext
 *   HTTP/WS is accepted exclusively for loopback (on-device dev/tests),
 *   never for a LAN address.
 * - mDNS discovery is an unauthenticated hint, not trust: a discovered hub
 *   is never saved or contacted with credentials until the user confirms
 *   its TLS certificate fingerprint (see [probeHubCertificate]).
 * - The hub LAN listener may use a Domus-local-CA-signed certificate (or an
 *   operator-provided certificate). Native trust remains TOFU leaf pinning:
 *   after the user confirms the fingerprint at pairing time it is stored
 *   (encrypted prefs) and every later connection must present exactly that
 *   leaf certificate. A changed certificate is rejected even if it would
 *   chain to a trusted CA. Unpinned endpoints use normal system trust and
 *   hostname checks.
 */
object HubEndpointPolicy {

    /** Returns the normalized secure endpoint, or null if it must be rejected. */
    fun normalizeSecureEndpoint(raw: String?): String? {
        val trimmed = raw?.trim().orEmpty()
        if (trimmed.isEmpty()) return null
        // Bare host/IP typed by the user defaults to HTTPS, never HTTP.
        val withScheme = if (trimmed.contains("://")) trimmed else "https://$trimmed"
        val uri = try {
            URI(withScheme)
        } catch (_: Exception) {
            return null
        }
        val scheme = uri.scheme?.lowercase() ?: return null
        val host = uri.host?.lowercase() ?: return null
        if (uri.userInfo != null || uri.query != null || uri.fragment != null) return null
        if (uri.port == 0 || uri.port > 65535) return null
        val secure = when (scheme) {
            "https", "wss" -> true
            "http", "ws" -> isLoopbackHost(host)
            else -> return null
        }
        if (!secure) return null
        val hostPart = if (host.contains(":")) "[$host]" else host
        val portPart = if (uri.port > 0) ":${uri.port}" else ""
        val pathPart = uri.path?.trimEnd('/').orEmpty()
        return "$scheme://$hostPart$portPart$pathPart"
    }

    fun isSecureEndpoint(raw: String?): Boolean = normalizeSecureEndpoint(raw) != null

    /** Normalized endpoint or throws; use before sending any credential. */
    fun requireSecureEndpoint(raw: String?): String =
        normalizeSecureEndpoint(raw)
            ?: throw IllegalArgumentException(
                "Endpoint hub non sicuro o mancante: usa HTTPS (es. https://192.168.1.50:8081). " +
                    "HTTP in chiaro verso la LAN non è consentito."
            )

    fun isLoopbackHost(host: String): Boolean {
        val h = host.lowercase().removeSurrounding("[", "]")
        return h == "localhost" || h == "::1" || h.startsWith("127.")
    }

    /** Host used as pin-storage key for an endpoint, or null if invalid. */
    fun pinKeyForEndpoint(raw: String?): String? {
        val normalized = normalizeSecureEndpoint(raw) ?: return null
        return try {
            URI(normalized).host?.lowercase()
        } catch (_: Exception) {
            null
        }
    }
}

/** Storage for TOFU certificate pins, keyed by hub host. */
interface HubPinStore {
    fun pinnedFingerprint(host: String): String? = null
    /** All confirmed pins; lets the trust manager match by certificate when
     *  the socket only exposes the resolved IP, not the paired hostname. */
    fun allPinnedFingerprints(): Set<String> = emptySet()
    fun savePinnedFingerprint(host: String, fingerprintSha256: String) {}
    fun clearPinnedFingerprint(host: String) {}
}

fun X509Certificate.sha256Fingerprint(): String =
    MessageDigest.getInstance("SHA-256").digest(encoded)
        .joinToString(":") { "%02X".format(it) }

fun normalizeFingerprint(raw: String?): String? {
    val hex = raw?.replace(":", "")?.replace(" ", "")?.trim()?.uppercase() ?: return null
    if (hex.length != 64 || hex.any { it !in '0'..'9' && it !in 'A'..'F' }) return null
    return hex.chunked(2).joinToString(":")
}

private fun systemTrustManager(): X509TrustManager {
    val factory = TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm())
    factory.init(null as KeyStore?)
    return factory.trustManagers.filterIsInstance<X509TrustManager>().first()
}

/**
 * Trust manager enforcing TOFU pins: a pinned host must present the pinned
 * leaf certificate; an unpinned host must pass normal system validation
 * (so an unknown self-signed certificate is rejected until pairing).
 */
class PinnedHubTrustManager(
    private val pinStore: HubPinStore,
    private val system: X509TrustManager = systemTrustManager()
) : X509ExtendedTrustManager() {

    private fun check(chain: Array<out X509Certificate>?, authType: String?, host: String?) {
        if (chain.isNullOrEmpty()) throw CertificateException("Empty certificate chain")
        val pin = host?.let { normalizeFingerprint(pinStore.pinnedFingerprint(it.lowercase())) }
        val presented = chain[0].sha256Fingerprint()
        if (pin == null && presented in pinStore.allPinnedFingerprints().mapNotNull { normalizeFingerprint(it) }) {
            // Exact certificate the user confirmed at pairing (host key was a
            // hostname, socket exposes only the IP): same hub identity.
            return
        }
        if (pin != null) {
            if (presented != pin) {
                throw CertificateException(
                    "Hub certificate changed for $host (pinned $pin, presented $presented). " +
                        "Re-pair the hub only if you replaced its certificate."
                )
            }
            return
        }
        system.checkServerTrusted(chain, authType)
    }

    override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) =
        check(chain, authType, null)

    // X509ExtendedTrustManager's abstract socket overload takes java.net.Socket
    // (not SSLSocket) on both Android and the JDK.
    override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?, socket: Socket?) =
        check(chain, authType, socket?.inetAddress?.hostAddress)

    override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?, engine: SSLEngine?) =
        check(chain, authType, engine?.peerHost)

    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) =
        system.checkClientTrusted(chain, authType)

    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?, socket: Socket?) =
        system.checkClientTrusted(chain, authType)

    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?, engine: SSLEngine?) =
        system.checkClientTrusted(chain, authType)

    override fun getAcceptedIssuers(): Array<X509Certificate> = system.acceptedIssuers
}

/** Applies pinning trust + hostname rules to an OkHttp builder. */
fun OkHttpClient.Builder.withHubPinning(pinStore: HubPinStore): OkHttpClient.Builder {
    val trustManager = PinnedHubTrustManager(pinStore)
    val sslContext = SSLContext.getInstance("TLS")
    sslContext.init(null, arrayOf(trustManager), null)
    sslSocketFactory(sslContext.socketFactory, trustManager)
    hostnameVerifier { hostname, session ->
        val pin = normalizeFingerprint(pinStore.pinnedFingerprint(hostname.lowercase()))
        if (pin != null) {
            val leaf = session.peerCertificates.firstOrNull() as? X509Certificate
            leaf != null && leaf.sha256Fingerprint() == pin
        } else {
            HttpsURLConnection.getDefaultHostnameVerifier().verify(hostname, session)
        }
    }
    return this
}

data class HubCertificateProbe(
    val endpoint: String,
    val fingerprintSha256: String,
    /** True when system trust + hostname already validate (public CA). */
    val systemTrusted: Boolean
)

/**
 * Opens a TLS handshake to [endpoint] WITHOUT sending any application data
 * or credentials, solely to read the leaf certificate fingerprint so the
 * user can confirm it during pairing (TOFU). Blocking: call off-main.
 */
fun probeHubCertificate(endpoint: String, timeoutMs: Int = 5000): HubCertificateProbe {
    val normalized = HubEndpointPolicy.requireSecureEndpoint(endpoint)
    val uri = URI(normalized)
    val host = uri.host ?: throw IllegalArgumentException("Endpoint senza host")
    val port = if (uri.port > 0) uri.port else 443

    var captured: Array<out X509Certificate>? = null
    val capturing = object : X509TrustManager {
        override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) {}
        override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) {
            captured = chain
        }
        override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
    }
    val context = SSLContext.getInstance("TLS")
    context.init(null, arrayOf(capturing), null)

    val socket = context.socketFactory.createSocket() as SSLSocket
    socket.use {
        it.connect(java.net.InetSocketAddress(host, port), timeoutMs)
        it.soTimeout = timeoutMs
        if (!HubEndpointPolicy.isLoopbackHost(host) && host.any { c -> c.isLetter() }) {
            try {
                val params = it.sslParameters
                params.serverNames = listOf(SNIHostName(host))
                it.sslParameters = params
            } catch (_: Exception) {
                // SNI is best-effort for the probe; pinning decides trust.
            }
        }
        it.startHandshake()
        val chain = captured ?: throw CertificateException("No certificate presented by $host")
        val leaf = chain[0]
        val systemTrusted = try {
            systemTrustManager().checkServerTrusted(chain, "RSA")
            HttpsURLConnection.getDefaultHostnameVerifier().verify(host, it.session)
        } catch (_: Exception) {
            false
        }
        return HubCertificateProbe(
            endpoint = normalized,
            fingerprintSha256 = leaf.sha256Fingerprint(),
            systemTrusted = systemTrusted
        )
    }
}
