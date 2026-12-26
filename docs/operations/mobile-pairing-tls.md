# Mobile pairing & TLS (Android / iOS)

The companion apps never use a hardcoded hub address and never send
credentials or bearer tokens over cleartext HTTP/WS to a LAN address
(plain HTTP is accepted only for loopback, for development/tests).

## Hub side

1. Enable the LAN HTTPS listener in domus.toml ([server.lan], enabled = true,
   port 8081 by default) and set cookie_secure = true. With no custom
   tls_cert_file/tls_key_file paths the hub creates a persistent local root
   CA at data/tls/lan-ca.crt (private key mode 0600) and issues the LAN
   server certificate from it. Both are reused across restarts. The hub logs
   the leaf and CA SHA-256 fingerprints. Browser devices must install the
   public root CA using the bootstrap process in pwa-lan-install.md; the
   installer-provisioned custom certificate paths also work.
2. Restrict TCP 8081 to the home subnet. While the listener is enabled the
   hub announces _domus._tcp via mDNS with the TLS port and
   fp=<fingerprint> TXT record (mdns_enabled = false disables the
   announcement).
3. Read the fingerprints on the hub to compare during native-app pairing:

   openssl x509 -in data/tls/lan.crt -noout -fingerprint -sha256
   openssl x509 -in data/tls/lan-ca.crt -noout -fingerprint -sha256

## Pairing (TOFU pinning)

- mDNS (_domus._tcp) discovery is an unauthenticated hint: any device on the
  LAN can advertise it. A discovered hub is therefore never saved or
  contacted with credentials automatically.
- At first login the app opens a TLS handshake without sending the password,
  reads the leaf certificate SHA-256 fingerprint, and asks the user to
  confirm it. Compare it with the leaf fingerprint above (or with the one
  shown by the hub/installer) before confirming.
- After confirmation the fingerprint is pinned on the device (Android:
  encrypted preferences; iOS: app-sandbox defaults — a fingerprint is not a
  secret). Every later REST/WebSocket connection must present exactly that
  leaf certificate; a changed leaf blocks the connection even if it chains
  to a public CA. Installing the local CA for browser use does not bypass
  or replace native-app pinning.
- If Domus reissues the leaf after an IP/host-name change, or if you
  deliberately replace the certificate, remove/re-pair the hub in the app
  and confirm the new fingerprint.

## mDNS announcement contract (hub)

The hub announces _domus._tcp with the TLS port (8081) whenever the LAN
HTTPS listener is enabled. For compatibility the apps map a legacy
announcement of port 8080 to 8081. The TXT record may carry
fp=<sha256 fingerprint hex, colons optional>; the apps parse it, but the
fingerprint actually presented in the TLS handshake — confirmed by the user —
is what gets pinned, never the TXT value alone.
