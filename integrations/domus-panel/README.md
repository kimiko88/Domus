# Domus Panel — ESP32 CYD

Standalone LVGL touchscreen client for Domus, targeting the **ESP32-2432S028** (2.8-inch, 240x320 CYD family board) as printed on the user's PCB. The reported single micro-USB connector matches the original ESP32-2432S028 CYD configuration, which normally uses an ILI9341 TFT and XPT2046 resistive touch. This is a strong identification, not a substitute for checking the PCB revision/controller before the first flash.

This is an initial firmware scaffold. Verify the PCB revision and pin mapping before flashing. The first milestone uses the authenticated REST API. WebSocket synchronization and device pairing are deferred until their contracts are implemented and tested.

## Goals
- Fast controls for lights, switches and scenes.
- Keep Domus as the source of truth and command dispatcher.
- Use a dedicated least-privilege Domus account.
- Keep the UI responsive during network operations.
- Distinguish live state from stale/offline state.

## Build
Install PlatformIO, then run:
    cd integrations/domus-panel
    pio run

Upload only after verifying the exact board and serial port:
    pio run -t upload
    pio device monitor

The firmware currently starts a local demo UI. Network credentials and Domus endpoint are not compiled into the firmware.

## Verified Domus API contract
- GET /api/v1/entities supports domain, area_id, device_id and writable filters.
- GET /api/v1/entities/{id} returns an entity.
- POST /api/v1/entities/{id}/command accepts {"service":"…","params":{…}}.
- Commands return HTTP 202 (accepted), not proof that the physical device changed state.
- Native login can request a Bearer token with X-Domus-Auth-Mode: bearer.

Entity JSON fields include id, entity_key, domain, name, writable, state, attributes, available and timestamps.

## Security
- HTTPS only; never disable certificate validation in production.
- Never put a session token in a URL or log it.
- Do not store plaintext passwords in source control.
- Restrict the panel account to the required rooms and entities.
- Future pairing should issue revocable panel-specific credentials.

## Status
- [x] PlatformIO project structure
- [x] LVGL display driver scaffold
- [x] Touch input scaffold
- [x] Demo home screen
- [x] Identify likely original micro-USB ESP32-2432S028 / ILI9341 variant
- [ ] Verify display output and calibrate touch on the physical board
- [ ] Wi-Fi provisioning and secure credential storage
- [ ] HTTPS certificate validation and native login
- [ ] Entity parsing and control
- [ ] WebSocket synchronization
- [ ] Per-panel pairing, revocation and OTA
