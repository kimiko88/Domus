package com.domus.app.unit

import com.domus.app.data.network.HubEndpointPolicy
import com.domus.app.data.network.normalizeFingerprint
import com.domus.app.data.storage.InMemoryTokenStorage
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class HubSecurityTest {

    @Test
    fun cleartextLanEndpointsAreRejected() {
        assertNull(HubEndpointPolicy.normalizeSecureEndpoint("http://192.168.1.100:8080"))
        assertNull(HubEndpointPolicy.normalizeSecureEndpoint("ws://192.168.1.100:8080/ws"))
        assertNull(HubEndpointPolicy.normalizeSecureEndpoint(""))
        assertNull(HubEndpointPolicy.normalizeSecureEndpoint(null))
        assertNull(HubEndpointPolicy.normalizeSecureEndpoint("https://user:pass@hub.local:8081"))
    }

    @Test
    fun httpsAndBareHostsDefaultToTls() {
        assertEquals(
            "https://192.168.1.50:8081",
            HubEndpointPolicy.normalizeSecureEndpoint("https://192.168.1.50:8081/")
        )
        assertEquals(
            "https://192.168.1.50:8081",
            HubEndpointPolicy.normalizeSecureEndpoint("192.168.1.50:8081")
        )
    }

    @Test
    fun loopbackHttpStaysAvailableForDevAndTests() {
        assertEquals(
            "http://127.0.0.1:8080",
            HubEndpointPolicy.normalizeSecureEndpoint("http://127.0.0.1:8080")
        )
    }

    @Test
    fun noHardcodedDefaultEndpointOrRemote() {
        val storage = InMemoryTokenStorage()
        assertNull(storage.getLocalEndpoint())
        assertNull(storage.getRemoteEndpoint())
    }

    @Test
    fun fingerprintNormalizationAndPinStorage() {
        val raw = "aa".repeat(32)
        val normalized = normalizeFingerprint(raw)
        assertEquals(95, normalized?.length)
        assertNull(normalizeFingerprint("not-a-fingerprint"))

        val storage = InMemoryTokenStorage()
        storage.savePinnedFingerprint("192.168.1.50", normalized!!)
        assertEquals(normalized, storage.pinnedFingerprint("192.168.1.50"))
        assertEquals(setOf(normalized), storage.allPinnedFingerprints())
    }
}
