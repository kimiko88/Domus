# Domus Panel — ESP32 CYD

Standalone LVGL touchscreen client for Domus, targeting the **ESP32-2432S028** (2.8-inch, 240x320 CYD family board) as printed on the PCB. The reported single micro-USB connector matches the original ESP32-2432S028 configuration, normally using an ILI9341 TFT and XPT2046 resistive touch. This is a strong identification, not a substitute for checking the PCB revision/controller.

The firmware starts a local demo dashboard, prints rate-limited touch diagnostics, provisions Wi-Fi and the Domus endpoint over USB serial, authenticates with a native Bearer session, and polls the entity collection. Available, writable light and switch entities are shown as touch controls. A command is displayed as accepted only after HTTP 202; the visible state changes only after the next entity poll. Touch calibration remains pending physical validation.

## Build and hardware validation

Install PlatformIO, then run:

    cd integrations/domus-panel
    pio run

Upload only after verifying the exact board and serial port:

    pio run -t upload
    pio device monitor

Serial monitor speed: **115200**. Structured logs include timestamp, severity and subsystem. Touch diagnostics print at most four coordinate samples per second. Credentials, bearer tokens, TOTP values, CA contents and HTTP request bodies are not logged. Touch raw values are diagnostic only; calibration limits and axis transforms in `include/board_config.h` are placeholders until measured on the physical board.

## Initial configuration over USB serial

Connect the panel by USB, open the monitor at 115200 baud and enter one command per line:

    ssid=YOUR_WIFI_SSID
    wifi_password=YOUR_WIFI_PASSWORD
    server=https://YOUR_DOMUS_HOST:8081
    username=YOUR_PANEL_USER
    password=YOUR_PANEL_PASSWORD

Then provide the trusted **CA certificate** in PEM format:

    ca_pem_begin
    -----BEGIN CERTIFICATE-----
    ...certificate body...
    -----END CERTIFICATE-----

    END_CA

The ESP32 TLS client validates the certificate chain and hostname. The default Domus-generated LAN certificate is a self-signed **server leaf**, not a CA certificate; do not assume that copying `data/tls/lan.crt` into the CA field will work. For a reliable local setup, create a small private CA, sign a server certificate for the exact hostname/IP used in `server=`, configure Domus to serve that signed certificate, and install only the CA certificate on the panel. Follow [TLS CA setup](docs/tls-ca-setup.md). Never disable TLS verification or use an arbitrary certificate.

If the account has 2FA enabled, the first login reports that a second factor is required. Enter a fresh code:

    two_factor_code=123456

The code is cleared from persistent configuration after a successful login. If it expires before login succeeds, enter a fresh one. Other commands:

- `status`: prints whether settings are present, never their secret values.
- `help`: prints setup instructions.
- `clear`: erases panel settings from NVS and restarts.

Wi-Fi credentials, account credentials and CA PEM are stored in ESP32 NVS via Preferences. This is persistent device storage, **not a hardware-backed secure element**. Use a dedicated Domus account with least privilege. Configure only over a trusted, physically connected USB serial session; do not leave a serial console exposed.

## Current network behavior

- Wi-Fi reconnect attempts are rate-limited; changing the SSID/password triggers reconnection.
- NTP time synchronization is required before TLS; if the network blocks NTP, HTTPS stays fail-closed.
- Login uses `POST /api/v1/auth/login` with `X-Domus-Auth-Mode: bearer`.
- API calls use `Authorization: Bearer <token>`.
- The entity list is polled every 30 seconds.
- Light/switch controls send a command and treat HTTP 202 only as acceptance; the UI waits for a subsequent entity poll to confirm the requested state.
- HTTP 401 clears the in-memory token and triggers a new login.
- TLS chain and hostname validation are enabled with the configured CA certificate.

## Verified Domus API contract

- `POST /api/v1/auth/login` accepts username, password and optional `two_factor_code`.
- Native clients must send `X-Domus-Auth-Mode: bearer` to receive the session token in the JSON response.
- `GET /api/v1/entities` supports `domain`, `area_id`, `device_id` and `writable` filters.
- `GET /api/v1/entities/{id}` returns an entity.
- `POST /api/v1/entities/{id}/command` accepts `{"service":"…","params":{…}}`.
- Commands return HTTP 202 (accepted), not proof that the physical device changed state.
- Entity JSON fields include id, entity_key, domain, name, writable, state, attributes and available. The current backend model encodes state and attributes as JSON strings.

## Security and limitations

- HTTPS only; certificate chain and hostname validation are mandatory.
- Never put a session token in a URL or log credentials/tokens.
- Do not store plaintext passwords in source control.
- Restrict the panel account to required rooms and entities.
- Treat 401 as a revoked/expired session and 403 as an authorization failure.
- NVS is not equivalent to a secure element; physical access to the board may expose stored material.
- The initial serial provisioning is intended for trusted USB access, not remote setup.
- Wi-Fi, NTP, TLS, login, polling and HTTP commands run in a dedicated FreeRTOS task pinned to core 0; the Arduino/LVGL loop never performs network I/O.
- The network task publishes copied UI snapshots behind a FreeRTOS mutex. LVGL is updated only by the main loop; touch actions enqueue command requests and return immediately.
- The network task owns serial provisioning and all mutable network/session state, avoiding concurrent access to Preferences, Wi-FiClientSecure and shared Strings.
- Queued touch commands carry the entity-list revision; requests from a stale screen are rejected rather than being applied to a different entity after a refresh.
- Serial logs classify HTTP 4xx as warnings and 5xx/transport errors as errors, and include request durations without bodies. Every 60 seconds the task reports free/minimum heap, largest 8-bit heap block, FreeRTOS stack high-water mark (`stack_hwm_raw`), Wi-Fi status code and RSSI when connected. The `status` serial command prints the same runtime memory/Wi-Fi diagnostics immediately.
- HTTP requests remain bounded by the configured timeout; a slow or unavailable server no longer blocks LVGL, although the network task itself waits for the request to finish.

## Task model

The `domus-net` FreeRTOS task is the sole owner of Wi-Fi, NTP, TLS clients, HTTP sessions, authentication token, Preferences updates and serial provisioning. It runs on ESP32 core 0 with a 16 KiB task stack. The Arduino `loop()` remains responsible for LVGL tick/timer handling and display/touch work. Network state is copied into a mutex-protected snapshot at a bounded cadence; entity commands are submitted through a bounded FreeRTOS queue. No LVGL object is accessed by the network task. The stack size and heap headroom still require measurement on the physical CYD, and the task must be exercised with repeated TLS reconnects before considering the implementation hardware-validated.

## Native policy tests and serial diagnostics

Run the hardware-independent policy tests from this directory with:

    sh test/run_native_tests.sh

The test executable is built in a temporary directory with the host C++ compiler. It checks wrap-safe deadlines, ON/OFF state-to-command mapping, allowed control domains and stale queued-command revision rejection. It does not replace an ESP32 firmware build or hardware/network testing.

Serial output uses records such as `[timestamp][WARN][COMMAND] ...` and `[timestamp][INFO][MEM] ...`. The `status` command never prints saved secrets. Redact network details from logs before sharing them publicly.

## Status

- [x] PlatformIO project structure
- [x] LVGL display driver scaffold
- [x] Touch input scaffold and serial diagnostics
- [x] Demo home screen
- [x] Serial provisioning and NVS persistence
- [x] Wi-Fi reconnect loop
- [x] NTP clock synchronization before TLS
- [x] HTTPS CA validation (no insecure fallback)
- [x] Native Bearer login with optional 2FA code
- [x] REST entity polling and online counters
- [ ] Verify display output and calibrate touch on physical board
- [ ] Build and test on the target ESP32 board
- [x] Add host-native tests for portable network policy and command safety
- [x] Add serial diagnostics for HTTP timing/errors, heap and task stack watermark
- [x] Move Wi-Fi/TLS/HTTP and serial provisioning into a dedicated FreeRTOS task
- [x] Publish network state through a mutex-protected UI snapshot and queue touch commands
- [x] Display available/writable light and switch entities
- [x] Send state-aware turn_on/turn_off commands and wait for server state polling
- [ ] Add climate/scene controls
- [ ] WebSocket synchronization
- [ ] Per-panel pairing, revocation and OTA
