import XCTest
@testable import DomusKit

final class MdnsDiscoveryEngineTests: XCTestCase {

    struct MockScanner: MdnsScannerProtocol {
        let returnHub: DiscoveredHub?

        func discover(serviceType: String, timeoutSeconds: Double) async -> DiscoveredHub? {
            return returnHub
        }
    }

    func testDiscoverySuccess() async {
        let mockHub = DiscoveredHub(name: "Domus Hub LAN", host: "192.168.1.50", port: 8080)
        let engine = MdnsDiscoveryEngine(customScanner: MockScanner(returnHub: mockHub))

        let result = await engine.discoverLocalHub(timeoutSeconds: 1.0)
        XCTAssertNotNil(result)
        XCTAssertEqual(result?.name, "Domus Hub LAN")
        XCTAssertEqual(result?.httpsBaseUrl, "https://192.168.1.50:8081")
        XCTAssertEqual(result?.wssBaseUrl, "wss://192.168.1.50:8081/api/v1/ws")
        XCTAssertEqual(result?.requiresPairingConfirmation, true)
    }

    func testDiscoveryTimeout() async {
        let engine = MdnsDiscoveryEngine(customScanner: MockScanner(returnHub: nil))

        let result = await engine.discoverLocalHub(timeoutSeconds: 0.1)
        XCTAssertNil(result)
    }
}
