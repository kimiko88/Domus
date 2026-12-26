# Domus security operations

Hardening notes for the P0 fixes (SEC-01…SEC-09, audit 2026-12-18). Domus is
a local-first hub: keep it on a trusted LAN or Tailscale/WireGuard. Do not
port-forward the plain-HTTP listener to the internet.

## First-boot setup (SEC-01)

- Set `DOMUS_SETUP_TOKEN` to a one-time secret of at least 32 characters
  (e.g. `openssl rand -hex 32`) before first boot, then present it in the
  `X-Domus-Setup-Token` header (or `setup_token` field) when creating the
  first admin. The token is consumed on success.
- Without a setup token, setup is accepted **only from loopback**. Provision
  via SSH/local console, or set the token and restart.
- Passwords must be 12–128 characters and not trivially guessable.

## Sessions and cookies (SEC-02, SEC-08)

- Session TTL defaults to 7 days, hard maximum 30 days
  (`DOMUS_AUTH_SESSION_TTL`); sliding renewal never extends past 30 days
  from creation. Kiosk/PIN sessions last at most 12 hours.
- Session tokens are stored only as SHA-256 hashes and delivered only via
  the HttpOnly cookie (never in JSON, never in WebSocket query strings;
  native clients use `Authorization: Bearer` or the
  `domus.session.<token>` WebSocket subprotocol).
- Behind a reverse proxy, set `DOMUS_TRUSTED_PROXIES` (comma-separated IPs
  or CIDRs of the proxy peers) so `X-Forwarded-Proto` is honoured only from
  them, and set `cookie_secure=true`. Startup logs a loud warning while the
  server listens beyond loopback over plain HTTP with insecure cookies.
- Upgrading invalidates existing sessions (hashed at rest): users log in
  again. Legacy plaintext PINs and invite/webhook secrets also stop working
  and must be recreated (fail closed).

## Kiosk / guest PINs (SEC-04)

- PINs are 6–12 digits, non-sequential, unique across accounts, Argon2id
  hashed, and guests always expire (max 30 days). Five failed attempts lock
  the source IP for 15 minutes (plus the persistent IP ban). Admin/operator
  accounts can never log in by PIN, so PIN login cannot bypass 2FA.

## Supervisor API (SEC-05)

- Management endpoints require `DOMUS_SUPERVISOR_TOKEN` (≥32 characters,
  header `X-Domus-Supervisor-Token`) or Unix peer credentials for root/the
  `domus` user. With neither, they fail closed (ping/health stay public).
- App manifests must pin `image_digest: sha256:<64 hex>`; the runtime pulls
  and runs `repo@sha256:<digest>` only, propagates pull errors, drops all
  capabilities, sets no-new-privileges and runs apps as `65534:65534`.
- Host networking for apps requires operator opt-in
  `DOMUS_SUPERVISOR_ALLOW_HOST_NETWORK=1` on the supervisor host.
- The core image has no mutable default: pass
  `-core-image repo@sha256:<digest>` to `domus-supervisor`.

## Cloud assistant (SEC-06)

- `DOMUS_CLOUD_ASSISTANT_TOKEN` must be at least 32 high-entropy characters
  (`openssl rand -hex 32`); weaker tokens disable the integration.
- Default scope is `light,switch,climate` only — lock/alarm/cover are never
  reachable unless explicitly allowlisted with
  `DOMUS_CLOUD_ASSISTANT_ALLOWED_DOMAINS`. Narrow further with
  `DOMUS_CLOUD_ASSISTANT_ALLOWED_ENTITIES` (comma-separated entity IDs).
- Rotation: set `DOMUS_CLOUD_ASSISTANT_TOKEN_NEXT` to the new token, switch
  the provider to it, then promote it to `DOMUS_CLOUD_ASSISTANT_TOKEN` and
  unset `_NEXT`. `DOMUS_CLOUD_ASSISTANT_TOKEN_EXPIRES_AT` (RFC3339)
  hard-expires tokens. Rotate at least every 90 days and on any suspected
  leak. Endpoints are rate limited per IP.

## Inbound webhooks (SEC-07)

- IDs carry 128 bits of entropy. A secret is mandatory: supply ≥16
  characters or one is generated and shown exactly once at creation. Only
  its SHA-256 hash is stored; list endpoints never return secrets.
- Authenticate with header `X-Domus-Token: <secret>`, or sign the raw body:
  `X-Domus-Signature: sha256=<hex HMAC-SHA256(key=SHA256(secret), body)>`.
  Secrets in the query string are not accepted.
- Executions are rate limited per webhook and per IP; credential headers are
  stripped before events reach automations/logbook.

## Invites (SEC-09)

- Invite tokens are hashed at rest, shown once at creation, expire within
  7 days, and are consumed atomically with account creation (a concurrent
  redemption creates exactly one account).

## MQTT / Mosquitto

- The Docker Compose Mosquitto runs without authentication and is therefore
  bound to `127.0.0.1` only. To serve LAN devices, configure
  `password_file`/`acl_file` first and only then widen the bind.

## LAN TLS + mDNS discovery (P1)

- The primary listener remains plain HTTP for a trusted LAN/Tailscale
  bootstrap only. The secure opt-in is [server.lan] enabled = true plus
  cookie_secure = true.
- When no custom certificate paths are supplied, Domus creates a persistent
  local root CA at data/tls/lan-ca.crt (private key data/tls/lan-ca.key,
  mode 0600) and a CA-signed LAN server certificate. Only the public root
  certificate is downloadable; the private CA key is never served.
- The startup log prints both the server-leaf and CA SHA-256 fingerprints.
  Browser devices must verify the CA fingerprint against the hub log before
  installing the root certificate. Android and Apple bootstrap downloads are
  documented in docs/operations/pwa-lan-install.md.
- A DHCP/IP or host-name change causes the leaf certificate to be reissued
  with updated SAN entries while the root CA remains stable. Native companion
  apps pin the leaf certificate with TOFU and therefore require confirmation
  after a leaf change.
- While LAN TLS is enabled the hub announces _domus._tcp (TLS port,
  TXT fp=<sha256 fingerprint>) for mobile discovery; set mdns_enabled = false
  to silence the announcement. mDNS is unauthenticated and is only a hint.

## Backup / restore (P1)

- Archives include `master.key` and a SHA-256 manifest; embedding the key
  in a plain (unencrypted) archive is refused unless explicitly allowed.
- New encrypted archives use Argon2id (64 MiB, t=3, p=4) + AES-256-GCM;
  legacy PBKDF2 archives remain restorable. Passphrases need ≥12 chars;
  supply them via `DOMUS_BACKUP_PASSPHRASE` or `-passphrase-file`, not argv.
- Restore validates everything in staging (hashes, SQLite
  integrity_check, key format, member allowlist/limits) and commits
  under a journal with rollback copies; an interrupted restore is rolled
  back on the next start. Stop the hub before restoring.

## Audit log (P1)

- Entries are hash-chained (SHA-256 prev/entry hashes); retention purge
  records a checkpoint anchor. The chain is verified at startup and any
  tampering is logged as an error. Pre-chain legacy rows are counted as
  unverifiable. This is tamper-evidence, not WORM immutability: an
  attacker with DB write access can rewrite the whole chain, so ship
  backups/logs off-box for stronger guarantees.
