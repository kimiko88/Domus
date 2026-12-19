package com.domus.app.data.mdns

import android.net.nsd.NsdManager
import android.net.nsd.NsdServiceInfo
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withTimeoutOrNull
import kotlin.coroutines.resume

interface MdnsScanner {
    suspend fun discoverService(serviceType: String, timeoutMs: Long): DiscoveredHub?
}

/**
 * A hub seen via mDNS. The announcement is unauthenticated: anyone on the
 * LAN can advertise `_domus._tcp`, so this is only a pairing hint. It must
 * never be saved or contacted with credentials until the user confirms the
 * TLS certificate fingerprint ([requiresPairingConfirmation]).
 *
 * The endpoint is always HTTPS/WSS. Hubs should announce their TLS port;
 * the legacy cleartext port 8080 is mapped to the LAN TLS listener (8081).
 * A hub may advertise its leaf fingerprint in the TXT record
 * (`fp=<sha256 hex, colons optional>`) so the pairing dialog can compare it
 * against the certificate actually presented.
 */
data class DiscoveredHub(
    val name: String,
    val host: String,
    val port: Int,
    val certFingerprintSha256: String? = null
) {
    val tlsPort: Int get() = if (port == 8080) 8081 else port
    val httpsBaseUrl: String get() = "https://$host:$tlsPort"
    val wssBaseUrl: String get() = "wss://$host:$tlsPort/api/v1/ws"
    val requiresPairingConfirmation: Boolean get() = true
}

class MdnsDiscoveryEngine(
    private val nsdManager: NsdManager? = null,
    private val customScanner: MdnsScanner? = null
) {
    companion object {
        const val SERVICE_TYPE = "_domus._tcp."
    }

    suspend fun discoverLocalHub(timeoutMs: Long = 1500L): DiscoveredHub? {
        if (customScanner != null) {
            return customScanner.discoverService(SERVICE_TYPE, timeoutMs)
        }

        if (nsdManager == null) {
            return null
        }

        return withTimeoutOrNull(timeoutMs) {
            suspendCancellableCoroutine { continuation ->
                var isResolved = false

                val discoveryListener = object : NsdManager.DiscoveryListener {
                    override fun onStartDiscoveryFailed(serviceType: String?, errorCode: Int) {
                        if (!isResolved && continuation.isActive) {
                            isResolved = true
                            continuation.resume(null)
                        }
                    }

                    override fun onStopDiscoveryFailed(serviceType: String?, errorCode: Int) {}

                    override fun onDiscoveryStarted(serviceType: String?) {}

                    override fun onDiscoveryStopped(serviceType: String?) {}

                    @Suppress("DEPRECATION")
                    override fun onServiceFound(serviceInfo: NsdServiceInfo?) {
                        serviceInfo?.let { info ->
                            nsdManager.resolveService(info, object : NsdManager.ResolveListener {
                                override fun onResolveFailed(serviceInfo: NsdServiceInfo?, errorCode: Int) {}

                                override fun onServiceResolved(resolvedInfo: NsdServiceInfo?) {
                                    if (!isResolved && continuation.isActive && resolvedInfo != null) {
                                        isResolved = true
                                        val host = resolvedInfo.host?.hostAddress ?: "127.0.0.1"
                                        val port = resolvedInfo.port
                                        val fingerprint = try {
                                            resolvedInfo.attributes["fp"]
                                                ?.toString(Charsets.UTF_8)
                                                ?.let { com.domus.app.data.network.normalizeFingerprint(it) }
                                        } catch (_: Exception) {
                                            null
                                        }
                                        val hub = DiscoveredHub(
                                            name = resolvedInfo.serviceName ?: "Domus Hub",
                                            host = host,
                                            port = port,
                                            certFingerprintSha256 = fingerprint
                                        )
                                        continuation.resume(hub)
                                    }
                                }
                            })
                        }
                    }

                    override fun onServiceLost(serviceInfo: NsdServiceInfo?) {}
                }

                try {
                    nsdManager.discoverServices(SERVICE_TYPE, NsdManager.PROTOCOL_DNS_SD, discoveryListener)
                } catch (e: Exception) {
                    if (continuation.isActive) continuation.resume(null)
                }

                continuation.invokeOnCancellation {
                    try {
                        nsdManager.stopServiceDiscovery(discoveryListener)
                    } catch (e: Exception) {}
                }
            }
        }
    }
}
