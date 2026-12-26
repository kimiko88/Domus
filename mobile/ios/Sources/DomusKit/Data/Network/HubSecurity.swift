import CryptoKit
import Foundation
import Security

/// Transport security policy for talking to a Domus hub (fail closed):
/// - No hardcoded hub address: an endpoint exists only if the user typed/
///   confirmed it or it was saved after a confirmed pairing.
/// - Credentials and bearer tokens only travel over HTTPS/WSS. Cleartext
///   HTTP/WS is accepted exclusively for loopback (dev/tests), never LAN.
/// - mDNS discovery is an unauthenticated hint, not trust: a discovered hub
///   is never saved or contacted with credentials until the user confirms
///   its TLS certificate fingerprint.
/// - The hub LAN listener may use a Domus-local-CA-signed certificate (or an
///   operator-provided certificate). Native trust remains TOFU leaf pinning:
///   the fingerprint confirmed at pairing is stored and every later
///   connection must present exactly that leaf certificate. A changed
///   certificate is rejected even if it chains to a trusted CA. Unpinned
///   endpoints use normal system trust and hostname validation.
public enum HubEndpointPolicy {

    public static func isLoopbackHost(_ host: String) -> Bool {
        let h = host.lowercased().trimmingCharacters(in: CharacterSet(charactersIn: "[]"))
        return h == "localhost" || h == "::1" || h.hasPrefix("127.")
    }

    /// Returns the normalized secure endpoint, or nil if it must be rejected.
    public static func normalizeSecureEndpoint(_ raw: String?) -> String? {
        let trimmed = raw?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        guard !trimmed.isEmpty else { return nil }
        // Bare host/IP typed by the user defaults to HTTPS, never HTTP.
        let withScheme = trimmed.contains("://") ? trimmed : "https://" + trimmed
        guard var components = URLComponents(string: withScheme),
              let scheme = components.scheme?.lowercased(),
              let host = components.host?.lowercased(),
              components.user == nil,
              components.password == nil,
              components.query == nil,
              components.fragment == nil else {
            return nil
        }
        if let port = components.port, port == 0 || port > 65535 { return nil }
        switch scheme {
        case "https", "wss":
            break
        case "http", "ws":
            guard isLoopbackHost(host) else { return nil }
        default:
            return nil
        }
        components.scheme = scheme
        components.host = host
        while components.path.hasSuffix("/") { components.path.removeLast() }
        return components.string
    }

    public static func pinKey(forEndpoint raw: String?) -> String? {
        guard let normalized = normalizeSecureEndpoint(raw) else { return nil }
        return URLComponents(string: normalized)?.host?.lowercased()
    }
}

public func normalizeFingerprint(_ raw: String?) -> String? {
    guard let raw else { return nil }
    let hex = raw.replacingOccurrences(of: ":", with: "")
        .replacingOccurrences(of: " ", with: "")
        .trimmingCharacters(in: .whitespaces)
        .uppercased()
    guard hex.count == 64, hex.allSatisfy({ $0.isHexDigit }) else { return nil }
    var parts: [String] = []
    var index = hex.startIndex
    while index < hex.endIndex {
        let next = hex.index(index, offsetBy: 2)
        parts.append(String(hex[index..<next]))
        index = next
    }
    return parts.joined(separator: ":")
}

public func sha256Fingerprint(of certificate: SecCertificate) -> String {
    let data = SecCertificateCopyData(certificate) as Data
    return SHA256.hash(data: data).map { String(format: "%02X", $0) }.joined(separator: ":")
}

public func leafFingerprint(of trust: SecTrust) -> String? {
    if let chain = SecTrustCopyCertificateChain(trust) as? [SecCertificate],
       let leaf = chain.first {
        return sha256Fingerprint(of: leaf)
    }
    return nil
}

/// TOFU pin storage. A fingerprint is not a secret; its integrity relies on
/// the app sandbox (UserDefaults), same as the saved endpoint itself.
public struct HubPinStore: Sendable {
    public static let shared = HubPinStore()
    public init() {}

    private func key(forHost host: String) -> String {
        "domus_hub_pin_" + host.lowercased()
    }

    public func pinnedFingerprint(host: String) -> String? {
        normalizeFingerprint(UserDefaults.standard.string(forKey: key(forHost: host)))
    }

    public func savePinnedFingerprint(host: String, fingerprintSha256: String) {
        guard let normalized = normalizeFingerprint(fingerprintSha256) else { return }
        UserDefaults.standard.set(normalized, forKey: key(forHost: host))
    }

    public func clearPinnedFingerprint(host: String) {
        UserDefaults.standard.removeObject(forKey: key(forHost: host))
    }
}

/// URLSession delegate enforcing TOFU pins on every hub connection.
public final class HubTLSDelegate: NSObject, URLSessionDelegate, @unchecked Sendable {
    public static let shared = HubTLSDelegate()
    private let pinStore: HubPinStore

    public init(pinStore: HubPinStore = .shared) {
        self.pinStore = pinStore
    }

    public func urlSession(
        _ session: URLSession,
        didReceive challenge: URLAuthenticationChallenge,
        completionHandler: @escaping (URLSession.AuthChallengeDisposition, URLCredential?) -> Void
    ) {
        guard challenge.protectionSpace.authenticationMethod == NSURLAuthenticationMethodServerTrust,
              let trust = challenge.protectionSpace.serverTrust else {
            completionHandler(.performDefaultHandling, nil)
            return
        }
        let host = challenge.protectionSpace.host.lowercased()
        if let pin = pinStore.pinnedFingerprint(host: host) {
            // Pinned hub: exact leaf match required, public CA or not.
            if leafFingerprint(of: trust) == pin {
                completionHandler(.useCredential, URLCredential(trust: trust))
            } else {
                completionHandler(.cancelAuthenticationChallenge, nil)
            }
            return
        }
        // Unpinned: normal system evaluation (rejects unknown self-signed
        // certificates until the user pairs the hub).
        var error: CFError?
        if SecTrustEvaluateWithError(trust, &error) {
            completionHandler(.performDefaultHandling, nil)
        } else {
            completionHandler(.cancelAuthenticationChallenge, nil)
        }
    }
}

public struct HubCertificateProbe: Equatable, Sendable {
    public let endpoint: String
    public let fingerprintSha256: String
    /// True when system trust already validates (public CA).
    public let systemTrusted: Bool
}

private final class HubCertificateProber: NSObject, URLSessionDelegate, URLSessionTaskDelegate, @unchecked Sendable {
    private var continuation: CheckedContinuation<HubCertificateProbe, Error>?
    private var endpoint: String = ""
    private var session: URLSession?

    func probe(endpoint: String) async throws -> HubCertificateProbe {
        guard let normalized = HubEndpointPolicy.normalizeSecureEndpoint(endpoint),
              let url = URL(string: normalized) else {
            throw DomusNetworkError.invalidURL(endpoint)
        }
        self.endpoint = normalized
        return try await withCheckedThrowingContinuation { continuation in
            self.continuation = continuation
            let config = URLSessionConfiguration.ephemeral
            config.timeoutIntervalForRequest = 5
            let session = URLSession(configuration: config, delegate: self, delegateQueue: nil)
            self.session = session
            // The challenge handler cancels before any HTTP data (and thus
            // any credential) is sent; only the TLS handshake happens.
            session.dataTask(with: url).resume()
        }
    }

    private func finish(with result: Result<HubCertificateProbe, Error>) {
        session?.invalidateAndCancel()
        session = nil
        continuation?.resume(with: result)
        continuation = nil
    }

    func urlSession(
        _ session: URLSession,
        didReceive challenge: URLAuthenticationChallenge,
        completionHandler: @escaping (URLSession.AuthChallengeDisposition, URLCredential?) -> Void
    ) {
        guard challenge.protectionSpace.authenticationMethod == NSURLAuthenticationMethodServerTrust,
              let trust = challenge.protectionSpace.serverTrust,
              let fingerprint = leafFingerprint(of: trust) else {
            completionHandler(.cancelAuthenticationChallenge, nil)
            finish(with: .failure(DomusNetworkError.invalidResponse))
            return
        }
        var error: CFError?
        let systemTrusted = SecTrustEvaluateWithError(trust, &error)
        completionHandler(.cancelAuthenticationChallenge, nil)
        finish(with: .success(HubCertificateProbe(
            endpoint: endpoint,
            fingerprintSha256: fingerprint,
            systemTrusted: systemTrusted
        )))
    }

    func urlSession(_ session: URLSession, task: URLSessionTask, didCompleteWithError error: Error?) {
        // Reached when the handshake itself fails (unreachable, not TLS...).
        if continuation != nil {
            finish(with: .failure(error ?? DomusNetworkError.notConnected))
        }
    }
}

/// Reads the hub leaf certificate fingerprint without sending credentials,
/// so the user can confirm it during pairing (TOFU).
public func probeHubCertificate(endpoint: String) async throws -> HubCertificateProbe {
    try await HubCertificateProber().probe(endpoint: endpoint)
}
