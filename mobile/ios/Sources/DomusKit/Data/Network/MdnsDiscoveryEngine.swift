import Foundation
import Network

/// Modello di un Hub Domus scoperto sulla rete locale via mDNS.
///
/// The announcement is unauthenticated: anyone on the LAN can advertise
/// `_domus._tcp`, so this is only a pairing hint. It must never be saved or
/// contacted with credentials until the user confirms the TLS certificate
/// fingerprint (`requiresPairingConfirmation`).
///
/// The endpoint is always HTTPS/WSS. Hubs should announce their TLS port;
/// the legacy cleartext port 8080 is mapped to the LAN TLS listener (8081).
/// A hub may advertise its leaf fingerprint in the TXT record
/// (`fp=<sha256 hex, colons optional>`).
public struct DiscoveredHub: Equatable, Hashable, Sendable {
    public let name: String
    public let host: String
    public let port: Int
    public let certFingerprintSha256: String?

    public init(name: String, host: String, port: Int, certFingerprintSha256: String? = nil) {
        self.name = name
        self.host = host
        self.port = port
        self.certFingerprintSha256 = certFingerprintSha256
    }

    public var tlsPort: Int { port == 8080 ? 8081 : port }

    public var httpsBaseUrl: String {
        "https://\(host):\(tlsPort)"
    }

    public var wssBaseUrl: String {
        "wss://\(host):\(tlsPort)/api/v1/ws"
    }

    public var requiresPairingConfirmation: Bool { true }
}

/// Protocollo per scanner mDNS, utile per mocking e testing.
public protocol MdnsScannerProtocol: Sendable {
    func discover(serviceType: String, timeoutSeconds: Double) async -> DiscoveredHub?
}

/// Flag atomico per evitare doppia resume della continuation.
private final class AtomicFlag: @unchecked Sendable {
    private let lock = NSLock()
    private var _value: Bool = false

    var value: Bool {
        lock.lock()
        defer { lock.unlock() }
        return _value
    }

    /// Imposta a true e restituisce se era già stato impostato prima.
    func testAndSet() -> Bool {
        lock.lock()
        defer { lock.unlock() }
        if _value { return true }
        _value = true
        return false
    }
}

/// Motore di discovery mDNS per trovare il server Domus sulla rete locale.
/// Usa `NWBrowser` di Network.framework per cercare il servizio `_domus._tcp`.
public actor MdnsDiscoveryEngine: Sendable {

    private let customScanner: (any MdnsScannerProtocol)?
    private var browser: NWBrowser?

    public init(customScanner: (any MdnsScannerProtocol)? = nil) {
        self.customScanner = customScanner
    }

    /// Cerca il servizio `_domus._tcp.local` per `timeoutSeconds` secondi.
    /// - Returns: `DiscoveredHub` con host, porta e URL se trovato, `nil` altrimenti.
    public func discoverLocalHub(timeoutSeconds: Double = 1.5) async -> DiscoveredHub? {
        if let customScanner {
            return await customScanner.discover(serviceType: "_domus._tcp", timeoutSeconds: timeoutSeconds)
        }

        return await withCheckedContinuation { continuation in
            let params = NWParameters()
            params.includePeerToPeer = true

            let descriptor = NWBrowser.Descriptor.bonjour(type: "_domus._tcp", domain: "local.")
            let newBrowser = NWBrowser(for: descriptor, using: params)
            self.browser = newBrowser

            let done = AtomicFlag()

            newBrowser.stateUpdateHandler = { state in
                switch state {
                case .failed, .cancelled:
                    if !done.testAndSet() {
                        continuation.resume(returning: nil)
                    }
                default:
                    break
                }
            }

            newBrowser.browseResultsChangedHandler = { results, _ in
                guard !done.value else { return }
                if let first = results.first {
                    var txtFingerprint: String? = nil
                    if case .bonjour(let txtRecord) = first.metadata {
                        txtFingerprint = normalizeFingerprint(txtRecord.dictionary["fp"])
                    }
                    switch first.endpoint {
                    case .service(let name, _, _, _):
                        let conn = NWConnection(to: first.endpoint, using: .tcp)
                        conn.stateUpdateHandler = { connState in
                            if case .ready = connState {
                                if let innerEndpoint = conn.currentPath?.remoteEndpoint,
                                   case let .hostPort(host, port) = innerEndpoint {
                                    let hub = DiscoveredHub(
                                        name: name,
                                        host: "\(host)",
                                        port: Int(port.rawValue),
                                        certFingerprintSha256: txtFingerprint
                                    )
                                    if !done.testAndSet() {
                                        continuation.resume(returning: hub)
                                    }
                                }
                                conn.cancel()
                            } else if case .failed = connState {
                                if !done.testAndSet() {
                                    continuation.resume(returning: nil)
                                }
                                conn.cancel()
                            }
                        }
                        conn.start(queue: .global())

                    default:
                        break
                    }
                }
            }

            newBrowser.start(queue: .global())

            // Timeout
            Task {
                try? await Task.sleep(nanoseconds: UInt64(timeoutSeconds * 1_000_000_000))
                newBrowser.cancel()
                if !done.testAndSet() {
                    continuation.resume(returning: nil)
                }
            }
        }
    }
}
