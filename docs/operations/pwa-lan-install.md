# Install Domus PWA over the local HTTPS network

Domus can serve its web app over the optional LAN HTTPS listener (port 8081
by default). When Domus manages the certificate, it creates a private local
root CA and a server certificate containing the current private LAN IPs plus
domus.local. Browsers do not trust a private CA until the household explicitly
installs its public root certificate.

## Verify the CA before installing it

1. On the tablet or phone, download the public certificate from the hub's
   primary HTTP address (port 8080 by default):

   - Android / Chromium browsers:
     https://<hub-ip>:8081/.well-known/domus/lan-ca.crt
   - iPhone / iPad profile:
     https://<hub-ip>:8081/.well-known/domus/lan-ca.mobileconfig

2. On the Domus host, read the CA fingerprint from the startup log
   (ca_sha256_fingerprint) or calculate it locally:

   openssl x509 -in data/tls/lan-ca.crt -noout -fingerprint -sha256

3. Compare the complete SHA-256 fingerprint with the value shown by the hub.
   Do not install a certificate whose fingerprint you cannot verify. The
   download routes contain only the public CA certificate; the private key
   data/tls/lan-ca.key is never exposed.

The initial certificate download uses the primary HTTP listener because the
browser cannot yet trust the LAN HTTPS certificate. Keep this bootstrap on a
trusted home network and verify the fingerprint out of band before installing
the CA.


## Existing installations using the standard installer

On older standard installations, the installer may have configured
`/etc/domus/tls/lan.crt` and `lan.key` as a self-signed server certificate.
Re-run the updated `deployments/scripts/install.sh`: it recognizes only the
installer-generated self-signed certificate (subject and issuer beginning
with `CN=Domus LAN (...)`), clears those two configuration paths, and leaves
the old files in place as backups. On the next service start Domus creates
the managed CA and the new LAN leaf below its writable data directory
(`/var/lib/domus/data/tls/` for the supplied systemd unit).

Operator-provided certificate paths are not migrated. For a manually managed
installation, leave a trusted custom certificate/key pair configured, or set
both `tls_cert_file` and `tls_key_file` to empty strings to opt into the
Domus-managed CA. Never clear only one of the two fields.

## Android (Chrome / Brave / Chromium)

1. Download lan-ca.crt and verify its fingerprint.
2. Open Android Settings → Security & privacy → More security settings →
   Encryption & credentials → Install a certificate → CA certificate.
   Names vary by Android release and manufacturer.
3. Select domus-lan-ca.crt from Downloads and approve the system warning
   after checking the certificate name.
4. Force-close and reopen the browser, then open
   https://<hub-ip>:8081/ or https://domus.local:8081/.
   The browser should show a secure connection without a certificate warning.
5. Use the browser menu's Install app / Add to Home screen action.

Android menu paths vary. Some managed devices or browser policies may prevent
installation of user-added CA certificates; in that case use a certificate
issued by a CA already trusted by the device or a managed-device trust policy.

## iPhone / iPad (Safari and iOS browsers)

1. Open the lan-ca.mobileconfig download on the Apple device.
2. Install the downloaded profile in Settings → General → VPN & Device
   Management (the exact label may vary).
3. Then open Settings → General → About → Certificate Trust Settings and
   enable full trust for Domus LAN Root CA.
4. Reopen Safari and visit the HTTPS LAN address. In Safari use Share →
   Add to Home Screen to add the PWA.

Manually installed root profiles are not automatically trusted for SSL/TLS on
Apple devices: the full-trust switch is required.

## Certificate lifecycle and native apps

The private CA remains stable across Domus restarts. If the LAN IP address or
host name changes, Domus reissues the leaf certificate with the current SAN
entries while retaining the same CA. A leaf fingerprint change requires
native Android/iOS companion apps that use TOFU pinning to confirm pairing
again. A deliberate CA rotation requires reinstalling the new root certificate
on every browser device.

If custom tls_cert_file and tls_key_file paths are configured, Domus does not
generate or expose a local CA. Supply a certificate from a trusted CA with the
correct IP/DNS Subject Alternative Names (SANs), or follow that CA's
device-trust procedure.
