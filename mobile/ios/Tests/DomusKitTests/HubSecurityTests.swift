import XCTest
@testable import DomusKit

final class HubSecurityTests: XCTestCase {

    func testCleartextLanEndpointsAreRejected() {
        XCTAssertNil(HubEndpointPolicy.normalizeSecureEndpoint("http://192.168.1.100:8080"))
        XCTAssertNil(HubEndpointPolicy.normalizeSecureEndpoint("ws://192.168.1.100:8080/ws"))
        XCTAssertNil(HubEndpointPolicy.normalizeSecureEndpoint(""))
        XCTAssertNil(HubEndpointPolicy.normalizeSecureEndpoint(nil))
        XCTAssertNil(HubEndpointPolicy.normalizeSecureEndpoint("https://user:pass@hub.local:8081"))
    }

    func testHttpsAndBareHostsDefaultToTls() {
        XCTAssertEqual(
            HubEndpointPolicy.normalizeSecureEndpoint("https://192.168.1.50:8081/"),
            "https://192.168.1.50:8081"
        )
        XCTAssertEqual(
            HubEndpointPolicy.normalizeSecureEndpoint("192.168.1.50:8081"),
            "https://192.168.1.50:8081"
        )
    }

    func testLoopbackHttpStaysAvailableForDevAndTests() {
        XCTAssertEqual(
            HubEndpointPolicy.normalizeSecureEndpoint("http://127.0.0.1:8080"),
            "http://127.0.0.1:8080"
        )
    }

    func testFingerprintNormalizationAndPinStorage() {
        let raw = String(repeating: "aa", count: 32)
        let normalized = normalizeFingerprint(raw)
        XCTAssertEqual(normalized?.count, 95)
        XCTAssertNil(normalizeFingerprint("not-a-fingerprint"))

        let store = HubPinStore.shared
        store.savePinnedFingerprint(host: "192.168.1.50", fingerprintSha256: raw)
        XCTAssertEqual(store.pinnedFingerprint(host: "192.168.1.50"), normalized)
        store.clearPinnedFingerprint(host: "192.168.1.50")
        XCTAssertNil(store.pinnedFingerprint(host: "192.168.1.50"))
    }
}
