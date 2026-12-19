# Mobile pairing & TLS (Android / iOS)

The companion apps never use a hardcoded hub address and never send
credentials or bearer tokens over cleartext HTTP/WS to a LAN address
(plain HTTP is accepted only for loopback, for development/tests).

## Hub side

1. Enable the LAN HTTPS listener in `domus.toml` (`[server.lan]`,
   `enabled = true`, port `8081` by default) and set
   `cookie_secure = true`. With no `tls_cert_file`/`tls_key_file` the hub
   generates a persistent self-signed certificate under `data/tls/`
   (key 0600, reused across restarts) and logs its SHA-256 fingerprint;
   the installer-provisioned paths also work. Restrict TCP 8081 to the
   home subnet. While the listener is enabled the hub announces
   `_domus._tcp` via mDNS with the TLS port and `fp=<fingerprint>` TXT
   record (`mdns_enabled = false` disables the announcement).
2. Read the certificate fingerprint to compare during pairing:

   ```sh
   openssl x509 -in /etc/domus/tls/lan.crt -noout -fingerprint -sha256
   ```

## Pairing (TOFU pinning)

- mDNS (`_domus._tcp`) discovery is an **unauthenticated hint**: any device
  on the LAN can advertise it. A discovered hub is therefore never saved or
  contacted with credentials automatically.
- At first login the app opens a TLS handshake **without sending the
  password**, reads the leaf certificate SHA-256 fingerprint, and asks the
  user to confirm it. Compare it with the fingerprint above (or with the
  one shown by the hub/installer) before confirming.
- After confirmation the fingerprint is pinned on the device (Android:
  encrypted preferences; iOS: app-sandbox defaults — a fingerprint is not a
  secret). Every later REST/WebSocket connection must present exactly that
  certificate; a changed certificate blocks the connection even if it
  chains to a public CA. Endpoints with a publicly valid certificate and
  no pin (typical remote access) use normal system trust.
- If you legitimately replace the hub certificate, remove/re-pair the hub
  in the app and confirm the new fingerprint.

## mDNS announcement contract (hub)

The hub announces `_domus._tcp` with the **TLS port** (8081) whenever the
LAN HTTPS listener is enabled (see above). For compatibility the
apps map a legacy announcement of port 8080 to 8081. The TXT record may
carry `fp=<sha256 fingerprint hex, colons optional>`; the apps parse it,
but the fingerprint actually presented in the TLS handshake — confirmed by
the user — is what gets pinned, never the TXT value alone.
