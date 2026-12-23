# Domus Panel — ESP32 CYD

Standalone LVGL touchscreen client for Domus, targeting the **ESP32-2432S028** (2.8-inch, 240x320 CYD family board) as printed on the PCB. The reported single micro-USB connector matches the original ESP32-2432S028 configuration, normally using an ILI9341 TFT and XPT2046 resistive touch. This is a strong identification, not a substitute for checking the PCB revision/controller before the first flash.

The firmware is still in the hardware-validation milestone. It starts a local demo UI and emits rate-limited raw/mapped touch coordinates over serial while the screen is touched. Network credentials and the Domus endpoint are not compiled into the firmware.

## Build and hardware validation

Install PlatformIO, then run:

    cd integrations/domus-panel
    pio run

Upload only after verifying the exact board and serial port:

    pio run -t upload
    pio device monitor

Serial monitor speed: **115200**. Touch diagnostics are currently enabled and print at most four coordinate samples per second. Touch raw values are diagnostic only; the calibration limits and axis transforms in `include/board_config.h` are placeholders until measured on the physical board.

When calibrating, touch the four corners and note the `raw=(x,y,z)` values. Update raw min/max and swap/invert flags only after checking that the mapped `screen=(x,y)` values correspond to the same corners. The touch controller uses its own SPI pin group; do not assume the TFT SPI pins are shared.

## Verified Domus API contract

- `POST /api/v1/auth/login` accepts username, password and optional `two_factor_code`.
- Native clients must send `X-Domus-Auth-Mode: bearer` to receive the session token in the JSON response.
- Authenticated requests send `Authorization: Bearer <token>`.
- `GET /api/v1/entities` supports `domain`, `area_id`, `device_id` and `writable` filters.
- `GET /api/v1/entities/{id}` returns an entity.
- `POST /api/v1/entities/{id}/command` accepts `{"service":"…","params":{…}}`.
- Commands return HTTP 202 (accepted), not proof that the physical device changed state.

Entity JSON fields include id, entity_key, domain, name, writable, state, attributes and available. The current backend model encodes state and attributes as JSON strings.

## Security

- HTTPS only; never disable certificate validation in production.
- Never put a session token in a URL or log credentials/tokens.
- Do not store plaintext passwords in source control.
- Restrict the panel account to the required rooms and entities.
- Treat 401 as a revoked/expired session and 403 as an authorization failure.
- Keep the panel UI's displayed state tied to the latest server response; a 202 command response is not a state update.

## Status

- [x] PlatformIO project structure
- [x] LVGL display driver scaffold
- [x] Touch input scaffold
- [x] Demo home screen
- [x] Identify likely original micro-USB ESP32-2432S028 / ILI9341 variant
- [x] Add rate-limited serial touch diagnostics
- [x] Correct touch-axis mapping when XY swap is enabled
- [ ] Verify display output and calibrate touch on the physical board
- [ ] Wi-Fi provisioning and secure credential storage
- [ ] HTTPS certificate validation and native login
- [ ] Entity parsing and control
- [ ] WebSocket synchronization
- [ ] Per-panel pairing, revocation and OTA
