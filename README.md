# Domus 🏠

> A lightweight, local-first, self-hosted smart home automation hub designed for Raspberry Pi 4.

**Read this README in:** **English** · [Italiano](README.it.md) · [Français](README.fr.md) · [Español](README.es.md) · [Deutsch](README.de.md) · [Русский](README.ru.md)

Domus is built in modern idiomatic Go and Vue 3 + TypeScript, designed as a high-performance, resource-efficient alternative to heavier home automation platforms. Core features run on your local network; optional cloud integrations require explicit configuration and are documented with their provider dependencies.

---

## ⚡ Highlights

- **Local-First Core**: Automations, state evaluation, MQTT communication, telemetry history, and dashboards run locally without Internet access.
- **Ultra-Low Resource Footprint**: Written in pure Go with zero CGO dependencies; runs comfortably in ~20-30 MB RAM on Raspberry Pi 4 ARM64.
- **Embedded SQLite in WAL Mode**: Fast concurrent telemetry reads and atomic writes with foreign key safety and zero external database services.
- **In-Memory Event Bus**: Decoupled, typed domain events dispatched asynchronously through bounded worker pools with handler isolation, bounded publish backpressure, and drop counters + a dead-letter ring exposed on the system metrics endpoint (drops are counted and logged, never silent; the bus is in-memory, so a crash still loses queued events).
- **Energy Tariff Planning**: 24-hour tariff preview and flexible-load scheduling model. Synthetic prices are labelled as estimates and cannot actuate devices; automatic control requires a current source-backed schedule and configured load power for cost estimates.
- **Cameras (RTSP/H.264 pipeline)**: Domus opens a real RTSP session per camera (`POST /api/v1/cameras/{id}/nvr/start`, Basic/Digest auth, TCP-interleaved RTP, reconnect with backoff), depacketizes H.264 with measured dimensions/FPS/keyframe/drop counters, optionally records raw + fragmented-MP4 segments (`DOMUS_NVR_RECORD_DIR`), serves authenticated WebRTC live view (pion/webrtc; `409` when no live H.264 stream instead of fabricated SDP), and can decode pixels via an external ffmpeg when enabled. Object/face/license-plate inference remains unavailable until a real ONNX/Coral/Hailo model runtime is configured; synthetic detections are disabled. See `docs/nvr-voice-wasm.md`.
- **In-Browser USB WebSerial Firmware Flasher**: One-click firmware flashing directly from the browser (Chrome, Edge) with automatic baud rate negotiation and Wi-Fi provisioning for ESP32, ESP8266, Tasmota, WLED, Sonoff, and ESPHome.
- **Visual Flowchart Automation Designer**: Interactive Node-RED-style SVG flowchart canvas for designing, inspecting, and dry-run simulating multi-branch automation pipelines.
- **High Availability (opt-in)**: consensus mode (`DOMUS_FAILOVER_MEMBERS` + node id + token) provides majority leader election with persisted votes, a majority-acked leader lease, fencing on mutating API requests, and asynchronous snapshot+WAL replication to standbys; the VIP is external keepalived tracking `/health/leader`. Legacy shared-storage lease mode remains available. Unconfigured, Domus is single-node and status reports `disabled`. See `docs/ha-consensus.md` for guarantees and limits (async replication RPO, restart-to-promote replica).
- **Voice Satellites (external wake-word service required)**: A Linux satellite captures ALSA audio and sends frames to an operator-provided Wyoming/openWakeWord service; Domus bundles no wake-word model (there is no included "Ehi Domus" model), so `wake_words` must explicitly name a model that service provides. Room-aware command resolution, pre-roll capture, and a software/file privacy mute are supported; there is no hardware mute switch integration.
- **Zero-Cloud Brand Discovery & LAN Pairing**: mDNS (DNS-SD) + SSDP discovery on the local link, identified by HTTP signature probes, with idempotent pairing that survives restart for Philips Hue (bridge-wide group), Shelly Gen1/Gen2, WLED, Tasmota and Sonoff LAN. TP-Link Kasa/Tapo, Nanoleaf and Yeelight are not implemented and are not auto-discovered; Tuya Local and Zigbee2MQTT have their own integrations. Discovery does not cross VLANs or Wi-Fi client isolation.
- **Vendor Integrations with explicit privacy boundaries**: Xiaomi miIO token-based local LAN discovery/control plus optional Xiaomi Open Platform OAuth, and VeSync Cloud access for supported Levoit purifiers. The local and cloud paths are documented separately; cloud connectors are opt-in.
- **Midea SmartHome local integration**: Local M-Smart LAN discovery and a capability-validated V2/V3 driver for A1 Midea/Comfee dehumidifiers, with encrypted V3 credentials, read-back-verified controls, and Domus humidity/temperature/tank entities. Other appliance families are discovered but remain marked unsupported until their dedicated driver is verified.
- **Cloud Voice Assistants (Optional & Privacy-First)**: Lambda OAuth2 bridge for Amazon Alexa Smart Home (v3) and Smart Home Actions for Google Home (`action.devices.SYNC`, `QUERY`, `EXECUTE`) while guaranteeing 100% local privacy by default through bearer token endpoints.
- **Time-Limited Shared Dashboards**: Cryptographically signed HMAC-SHA256 temporary tokens for sharing specific dashboards with guests or kiosk screens (`/share/:token`) without exposing admin credentials.
- **Industrial Automation Protocol Bridges**: Native Modbus TCP adapter for commercial solar inverters and heat pumps (coils, registers, float32, scaling factors), alongside a pure Go KNXnet/IP tunneling client (real CONNECT handshake with gateway-assigned channel, heartbeat, TUNNELLING_ACK/retransmit) for European wired installations (DPT 1.001, 5.001, 9.001, 14.056; not yet verified against physical KNX hardware).
- **Distributed Tracing (OpenTelemetry)**: Full W3C `traceparent` context propagation (`00-<trace_id>-<span_id>-01`) across incoming HTTP requests, asynchronous internal Event Bus dispatches, and SQLite WAL database operations.
- **Native Mobile Companion Apps (iOS & Android)**: Native companion apps in Swift/SwiftUI (WidgetKit, CarPlay, ActivityKit) and Kotlin/Jetpack Compose (Glance widgets, Quick Settings Tiles, Biometrics), with mDNS discovery (`_domus._tcp.local`) and WebSocket live sync. Screens show only hub data: on error or empty results they stay empty instead of showing sample data.
- **Outbound Webhook Dispatcher**: Asynchronous event dispatching engine with HMAC-SHA256 request signing (`X-Domus-Signature`), wildcard event pattern matching (e.g. `alarm.*`, `entity.state_changed`, `*`), bounded worker pool, automatic fail count tracking, and immediate testing endpoints.
- **Comprehensive API & Network Hardening**: Request body size limitation (`MaxBodySize` 4 MB limit) against DoS payload inflation, token bucket rate limiting on authentication and sensitive endpoints, strict CORS/CSP policies, and automatic CSRF header injection.
- **Security Alarm Control Panel**: Built-in multi-state security alarm system (Away, Home, Night, Disarmed) with entry/exit delays; configured siren entities are commanded through the normal device-command bus (dispatch is reported, physical confirmation depends on the device integration).
- **Shared Family Shopping List**: Collaborative real-time shopping list with department categorization and instant WebSocket synchronization across family members.
- **Pantry & Recipe Management**: JSON recipe import, ingredient inventory, meal planning, missing-ingredient analysis and shopping-list suggestions.
- **Large Collection Pagination**: Server-side paging for pantry items, recipes, medicines, expenses, chores and audit records, with page sizes of 10, 25 or 100 and matching-result counts.
- **Mobile Meal Planner UX**: Debounced recipe search (two-character minimum, 250 ms delay, up to ten results) and responsive one-column recipe cards on narrow screens.
- **Security Hardening**: Argon2id password hashing, session cookies with SameSite/HttpOnly, CSRF protection, rate limiting, and tamper-evident hash-chained audit logging.
- **Encrypted Backup & Restore**: AES-256-GCM encrypted backup archives with PBKDF2 key derivation and path-traversal-safe restore CLI.
- **Progressive Web App (PWA)**: Vue 3 + TypeScript + Vite + Pinia single-page application with glassmorphic dark UI, real-time WebSocket live sync, and mobile installability.
- **Multi-Language Frontend**: Full internationalization (i18n) across **Italiano 🇮🇹, English 🇬🇧, Français 🇫🇷, Español 🇪🇸, Deutsch 🇩🇪 and Русский 🇷🇺**, with localization parity covered by automated tests.
- **Interactive OpenAPI Documentation**: Embedded OpenAPI 3.1 specification and Swagger UI accessible directly at `/docs`.
- **TDD (Test-Driven Development)**: Comprehensive unit tests, repository integration tests, and full-stack end-to-end (E2E) suites across backend, web, iOS, and Android.

---

## 📁 Repository Structure

```
domus/
├── cmd/
│   ├── domus/              # Main hub entrypoint (server, event bus, db wiring)
│   └── domus-cli/          # CLI utility for administration, backup, and restore
│
├── internal/
│   ├── domain/             # Pure business models and port interfaces (zero dependencies)
│   │   ├── alarm/          # Alarm control panel states and PIN validation
│   │   ├── area/           # Room and area spatial hierarchies
│   │   ├── audit/          # Security audit log entities
│   │   ├── automation/     # JSON DSL triggers, conditions, actions, and runs
│   │   ├── camera/         # Cameras, motion zones, AI detection events
│   │   ├── chore/          # Chores and recurrence schedules
│   │   ├── cloud_assistant/# Alexa Smart Home & Google Actions models
│   │   ├── dashboard/      # Custom widget dashboards & share token models
│   │   ├── device/         # Physical hardware abstractions
│   │   ├── energy/         # Energy tariffs, load shedding, flexible loads
│   │   ├── entity/         # Typed domain entities (lights, switches, sensors, climate)
│   │   ├── events/         # Typed domain events, bus interface & W3C trace context
│   │   ├── floor/          # Multi-level floor plans and interactive markers
│   │   ├── helper/         # Virtual helpers (input booleans, numbers, timers)
│   │   ├── history/        # Telemetry historical state models
│   │   ├── integration/    # Hardware and cloud adapter models
│   │   ├── mesh/           # Zigbee mesh topology and direct bindings
│   │   ├── scene/          # Multi-device preset scenes
│   │   ├── shopping/       # Shared family shopping list items
│   │   └── user/           # User authentication and RBAC roles
│   │
│   ├── application/        # Application services and use cases
│   │   ├── alarm/          # Alarm panel state machine service
│   │   ├── assistant/      # Local LLM voice assistant & satellite dispatcher
│   │   ├── auth/           # Login, wizard setup, session management, rate limiter, family invites
│   │   ├── automation/     # Rule evaluator and asynchronous execution engine
│   │   ├── backup/         # AES-256-GCM backup and idempotent restore service
│   │   ├── brand/          # Zero-cloud LAN discovery and 1-click pairing service
│   │   ├── camera/         # Camera streams, zones, and local ONNX vision pipeline
│   │   ├── cloud_assistant/# Alexa Directive & Google Smart Home fulfillment service
│   │   ├── dashboard/      # Dashboard CRUD & temporary HMAC-SHA256 share service
│   │   ├── energy/         # Tariffs evaluator & flexible load scheduler
│   │   ├── history/        # Batched state recorder and retention cleanup worker
│   │   ├── mesh/           # Zigbee direct binding manager
│   │   ├── ota/            # Firmware catalog and WebSerial provisioning
│   │   ├── scene/          # Scene activation dispatcher
│   │   └── shopping/       # Real-time shopping list service
│   │
│   ├── infrastructure/     # Implementation of technical ports
│   │   ├── config/         # TOML + env variable loader, PBKDF2/AES-GCM secrets
│   │   ├── crypto/         # Argon2id password hasher
│   │   ├── eventbus/       # Bounded in-memory event bus with trace context propagation
│   │   ├── mqtt/           # Paho MQTT v3.1.1 client wrapper with auto-reconnect
│   │   ├── sqlite/         # SQLite driver (pure Go), WAL pragma, embedded migrations & query tracing
│   │   └── websocket/      # Real-time WebSocket broadcast hub
│   │
│   ├── interfaces/         # Transport layer
│   │   ├── http/           # Chi router, security headers, CORS, handlers
│   │   │   ├── handlers/   # REST API endpoint handlers (cloud, dashboard share, alarm, etc.)
│   │   │   ├── middleware/ # W3C TraceContext, Auth, RBAC, CSRF, rate limit, security headers, logger
│   │   │   └── swagger/    # Embedded OpenAPI 3.1 YAML and Swagger UI
│   │   └── websocket/      # WebSocket client connection upgrade handler
│   │
│   └── plugins/            # Protocol integration adapters
│       ├── ble_proxy/      # Bluetooth Low Energy proxy & beacon tracker
│       ├── cloud/          # Circuit breaker and cloud provider stubs
│       ├── esphome_mqtt/   # ESPHome telemetry and command mapper
│       ├── homekit/        # HomeKit entity mapping; HAP transport is experimental/unavailable
│       ├── knx/            # European wired KNXnet/IP UDP tunneling client & DPT codec
│       ├── matter/         # Matter protocol scaffold; real controller/commissioning is experimental
│       ├── modbus_tcp/     # Industrial Modbus TCP adapter (inverters, heat pumps, energy meters)
│       ├── mqtt_generic/   # Topic-to-entity MQTT generic adapter
│       ├── tuya_local/     # Local LAN protocol for Tuya devices (zero cloud)
│       ├── wasm/           # Sandboxed WebAssembly plugin runtime
│       ├── wyoming/        # Wyoming protocol integration for voice satellites
│       ├── zigbee2mqtt/    # Zigbee2MQTT device discovery and status mapper
│       └── zwave_js/       # Z-Wave JS WebSocket driver (switches, sensors, meters)
│
├── web/                    # Frontend Vue 3 + TypeScript Progressive Web App
│   ├── src/
│   │   ├── api/            # Typed REST client and models (with CSRF auto-injection)
│   │   ├── components/     # Modals (Flowchart, Flasher, Satellites), cards, charts
│   │   ├── locales/        # it.json, en.json, fr.json, es.json, de.json, ru.ts + i18n tests
│   │   ├── router/         # Vue router with navigation auth guards
│   │   ├── stores/         # Pinia stores (auth, family, entities, devices, automations, etc.)
│   │   └── views/          # Dashboard, Energy, Cameras, Shopping, Integrations, Automations, etc.
│   └── package.json
│
├── mobile/                 # Native Mobile Companion Apps (no WebViews)
│   ├── ios/                # DomusKit (Swift, SwiftUI, WidgetKit, CarPlay, ActivityKit)
│   └── android/            # com.domus.app (Kotlin 2.x, Jetpack Compose, Glance, TileService)
│
├── os/                     # Domus OS Buildroot BSP & Embedded Linux Appliance (RPi4 ARM64)
│   ├── configs/            # Buildroot defconfigs (domus_rpi4_defconfig)
│   ├── board/              # Board configurations, genimage GPT, config.txt, cmdline.txt, boot.cmd
│   ├── build-container/    # Docker build container (not hermetic/reproducible)
│   └── scripts/            # Build and validation scripts (build.sh)
│
├── docs/
│   ├── adr/                # Architecture Decision Records (ADR-001 to ADR-013)
│   ├── integrations/       # Provider and device integration guides
│   ├── openapi/            # OpenAPI 3.1 YAML REST specification
│   ├── os/                 # Domus OS BSP and Appliance guides (MS-OS-01)
│   ├── QUICK-START.md      # Common daily workflows and first steps (IT)
│   ├── QUICK-START.*.md    # Localized quick starts (EN, FR, ES, DE, RU)
│   ├── USER-MANUAL.md      # Comprehensive user and administrator manual (IT)
│   ├── PAGINATION.md       # Paged collection REST contract
│   ├── README.md           # Documentation index and language coverage
│   └── UX-ROADMAP.md       # Mobile-first UX audit and prioritized improvements
│
├── deployments/
│   ├── docker/             # Multi-stage Dockerfile and Docker Compose stack
│   ├── systemd/            # Hardened Linux systemd service unit
│   └── scripts/            # Non-interactive install and uninstall automation scripts
│
├── Makefile                # Build, test, lint, run and Domus OS targets
├── .golangci.yml           # Static analysis and linter configuration
└── domus.toml.example      # Reference configuration template
```

---

## ⚡ Domus OS: Purpose-Built Embedded Linux Appliance

Domus OS is an **experimental** immutable Linux appliance image for **Raspberry Pi 4 Model B (ARM64)**, built with **Buildroot 2024.02 LTS**, **Linux 6.6 LTS**, and **U-Boot**:

- **Dual-slot A/B updates** with automated rollback on failure.
- **Immutable SquashFS** read-only root filesystem.
- **Dedicated persistent `/data` partition** for SQLite WAL, configurations, and apps.
- **Experimental**: the image pipeline cross-compiles `domus-supervisor` and selects containerd/runc, and fails the build if the supervisor binary, containerd, or an operator-provided RAUC CA (`DOMUS_RAUC_CA_CERT`) is missing. No project RAUC CA ships in the repo, the Domus Core container image must still be provisioned/pinned by the operator, and the build is not hermetic or reproducible (Buildroot tarball integrity is verified only when `BUILDROOT_SHA256` is set). Not yet validated on physical hardware.

```bash
# Validate BSP configuration and partition scheme
make os-validate

# Run BSP automated test suite
make os-test

# Build complete raw flashable disk image (.img) via Docker
make os-build
```

See [MS-OS-01-BSP-GUIDE.md](docs/os/MS-OS-01-BSP-GUIDE.md) for full instructions.

---

## 🚀 Quick Start & Installation

### Option 1: Automated Non-Interactive Script (Raspberry Pi & Linux)

The fastest way to install Domus as a production systemd service on Raspberry Pi OS or Debian/Ubuntu:

```bash
# Clone the repository
git clone https://github.com/domus-hub/domus.git
cd domus

# Run the automated installer with root privileges
sudo ./deployments/scripts/install.sh
```

The script automatically detects system architecture (`arm64`, `amd64`), provisions unprivileged system user `domus`, creates directories (`/var/lib/domus`, `/etc/domus`), compiles or copies binaries, installs the systemd unit, and enables the service. It also generates a P-256 VAPID keypair for browser Web Push on first install and stores `DOMUS_VAPID_PUBLIC_KEY`, `DOMUS_VAPID_PRIVATE_KEY`, and `DOMUS_VAPID_SUBJECT` in `/etc/domus/domus.env`. The keys are preserved on upgrades; set a real contact URI (for example `mailto:admin@example.com`) in that file and restart `domus` to change the default `mailto:domus@localhost` subject.

To uninstall:
```bash
sudo ./deployments/scripts/uninstall.sh
```

---

### Option 2: Docker Compose (Recommended for Containerized Environments)

Run Domus along with an Eclipse Mosquitto MQTT broker:

```bash
docker compose -f deployments/docker/docker-compose.yml up -d --build
```

The hub will be reachable at `http://localhost:8080`.

---

### Option 3: Local Development (Go + Node)

#### Prerequisites
- **Go**: 1.23 or newer
- **Node.js**: 20 or newer
- **Make** (optional, recommended)

```bash
# 1. Start the Go backend
make run

# 2. In another terminal, start the web frontend dev server
cd web
npm install
npm run dev
```

Navigate to `http://localhost:5173` for the frontend with hot-reload, or `http://localhost:8080` for the backend.

---

## Configuration sources and precedence

Domus composes configuration in increasing order of precedence:

1. built-in defaults;
2. keys defined in the TOML file selected with `-config`;
3. recognized `DOMUS_*` environment variables.

A non-empty environment variable overrides the corresponding TOML value. An unset or empty variable leaves the TOML value in place, or the built-in default when the TOML key is absent. Domus validates the final merged configuration after applying all sources, so semantic constraints apply equally to defaults, TOML values, and environment overrides. Invalid values fail startup; they are never silently ignored.

Durations use Go duration syntax, such as `168h` (7 days) and `720h` (30 days). `auth.session_ttl` is capped at 720 hours. For example, `DOMUS_AUTH_SESSION_TTL=4320h` is rejected even when the TOML file contains a valid value. Environment variables can be supplied through the systemd environment file (for example, `/etc/domus/domus.env`) or the process environment.

At startup, structured logs include `config_toml_loaded`, `config_source_precedence`, and `config_env_overrides`, which lists the names of recognized environment variables that were applied. For security, only variable names are logged, never their values; tokens and credentials are not exposed.

## 📖 API Documentation (Embedded Swagger UI)

Domus ships with an embedded OpenAPI 3.1 specification and self-contained Swagger UI.
Once the server is running, explore and test the endpoints directly in your browser:

- **Swagger UI Explorer**: [http://localhost:8080/docs](http://localhost:8080/docs) (or `/swagger`)
- **Raw OpenAPI YAML Spec**: [http://localhost:8080/api/openapi.yaml](http://localhost:8080/api/openapi.yaml)
- **Health Check**: [http://localhost:8080/health](http://localhost:8080/health)

---

## 🔐 Administration & Backup CLI (`domus-cli`)

Domus includes a dedicated administration tool for backups and disaster recovery:

```bash
# Display CLI version and help
domus-cli help

# Create a plain .tar.gz backup
domus-cli backup -db /var/lib/domus/domus.db -config /etc/domus/domus.toml -out /backups

# Create an encrypted AES-256-GCM backup (.tar.gz.enc)
domus-cli backup -db /var/lib/domus/domus.db -out /backups -passphrase "MySuperSecretKey"

# Restore from plain backup
domus-cli restore -archive /backups/domus-backup-20261004-120000.tar.gz -out /var/lib/domus

# Restore from encrypted backup
domus-cli restore -archive /backups/domus-backup-20261004-120000.tar.gz.enc -out /var/lib/domus -passphrase "MySuperSecretKey"
```

---

## 🌍 Frontend Localization (i18n)

The user interface supports six languages:
- 🇮🇹 **Italiano** (Predefinito)
- 🇬🇧 **English**
- 🇫🇷 **Français**
- 🇪🇸 **Español**
- 🇩🇪 **Deutsch**
- 🇷🇺 **Русский**
Language selection is persisted to local storage and dynamically reactive across all views, controls, navigation bars, modals, and audit logs.

---

## 🧪 Testing & Quality Assurance

Domus is built using strict **Test-Driven Development (TDD)**:

```bash
# Run all Go backend tests (unit, integration, and E2E)
go test ./... -v

# Run all Vue 3 / Pinia frontend tests (Vitest)
cd web && npm run test:run

# Verify production frontend build & TypeScript types
cd web && npm run build
```

---

## 🗺️ Roadmap & Milestones

- [x] **MS-01: Foundation & Skeleton** — Pure Go SQLite in WAL mode, bounded in-memory event bus, TOML loader, HTTP server, E2E suite, Docker/Systemd.
- [x] **MS-02: Auth, RBAC & First API** — Argon2id hashing, session cookies, CSRF protection, admin onboarding wizard, audit repository.
- [x] **MS-03: MQTT Generic & Entity Model** — Entity, Device, Area, Integration models, MQTT adapter, WebSocket live feed, REST commands.
- [x] **MS-04: Zigbee2MQTT & ESPHome** — Z2M discovery and state mapper, ESPHome MQTT mapper, Cloud resilience circuit breaker.
- [x] **MS-05: Automation Engine v1** — Structured JSON DSL, trigger/condition/action evaluator, runner pool, scenes CRUD & activator.
- [x] **MS-06: Frontend Core** — Vue 3 + TypeScript + Vite + Pinia PWA, live dashboard, responsive glassmorphic cards.
- [x] **MS-07: Frontend Automations & Scenes** — Visual DSL automation builder, execution runs drawer, scene manager.
- [x] **MS-08: Telemetry History & Metrics** — Batched state history recorder, scheduled retention worker, Chart.js time-series, system metrics.
- [x] **MS-09: Hardening & Backup/Restore** — Security headers (HSTS, CSP, XSS), CORS, audit log viewer, AES-256-GCM encrypted backup/restore CLI.
- [x] **MS-10: Final ARM64 Packaging & Release** — Multi-stage ARM64 Dockerfile, non-interactive installation scripts, embedded OpenAPI/Swagger UI, complete ADRs, 5-language localization.
- [x] **MS-11: Multi-Client Family & Granular RBAC** — Concurrent multi-client sessions, creator-defined roles (admin, operator, viewer), secure invite links (`/register?token=...`), and family member governance.
- [~] **MS-12: Advanced Native Ecosystem & Strategic Innovations** — Foundations are present, but selected subsystems remain experimental or gated: real Matter commissioning, HomeKit HAP transport, production AI inference and source-backed dynamic tariff actuation. See [Phase 0 reliability status](docs/operations/phase-0-reliability.md).

---

## 📖 Documentation

Domus provides a localized project overview and quick-start path in all six UI languages:

| Language | README | Quick start |
|---|---|---|
| English | [README.md](README.md) | [Quick start](docs/QUICK-START.en.md) |
| Italian | [README.it.md](README.it.md) | [Guida rapida](docs/QUICK-START.md) |
| French | [README.fr.md](README.fr.md) | [Démarrage rapide](docs/QUICK-START.fr.md) |
| Spanish | [README.es.md](README.es.md) | [Inicio rápido](docs/QUICK-START.es.md) |
| German | [README.de.md](README.de.md) | [Schnellstart](docs/QUICK-START.de.md) |
| Russian | [README.ru.md](README.ru.md) | [Краткое руководство](docs/QUICK-START.ru.md) |

- **[Full user manual](docs/USER-MANUAL.md)** — Installation, configuration, workflows and known limitations (Italian; 44 sections).
- **[Pagination API contract](docs/PAGINATION.md)** — Request parameters, endpoints, filters, response envelopes and legacy compatibility.
- **[Documentation index](docs/README.md)** — Language coverage, user guides, integrations and architecture references.
- **[UX audit and roadmap](docs/UX-ROADMAP.md)** — Applied changes and prioritized UX proposals.
- **[In-app guide](web/src/views/GuideView.vue)** — Search, category filters and interactive tour (localized in all six UI languages).
- **[Swagger UI](http://localhost:8080/docs)** — Interactive REST API documentation (when the server is running).
- **[OpenAPI YAML](docs/openapi/domus.yaml)** — Complete OpenAPI 3.1 specification, including paged list endpoints.
- **[Xiaomi Home & Imou Life](docs/integrations/xiaomi-home-imou-life.md)** — Local Xiaomi MiIO, LAN token, Xiaomi Open Platform OAuth and Imou Life.
- **[VeSync Cloud](docs/integrations/vesync.md)** — Account setup, Levoit connectivity, encrypted session, supported models and troubleshooting.
---

## 📜 Architecture Decision Records (ADRs)

### Domus Core
- [ADR-001: Modular Monolith Architecture with Hexagonal Ports & Adapters](docs/adr/ADR-001-modular-monolith.md)
- [ADR-002: SQLite with Write-Ahead Logging (WAL) and Pure Go Driver](docs/adr/ADR-002-sqlite-wal.md)
- [ADR-003: In-Memory Bounded Event Bus](docs/adr/ADR-003-event-bus-in-memory.md)
- [ADR-004: Structured JSON DSL for Automations and Scenes](docs/adr/ADR-004-json-dsl-automations.md)
- [ADR-005: AES-256-GCM Secrets Encryption and Idempotent Backup/Restore](docs/adr/ADR-005-secrets-encryption-and-backup.md)
- [ADR-006: Packaging, Multi-Architecture Containerization, and Offline Deployment](docs/adr/ADR-006-packaging-and-offline-deployment.md)

### Domus OS
- [ADR-007: Buildroot for Domus OS](docs/adr/ADR-007-buildroot-for-domus-os.md)
- [ADR-008: containerd Runtime](docs/adr/ADR-008-containerd-runtime.md)
- [ADR-009: Atomic A/B Updates with RAUC](docs/adr/ADR-009-atomic-ab-updates-rauc.md)
- [ADR-010: SquashFS and Stateless Root Filesystem](docs/adr/ADR-010-squashfs-and-stateless-rootfs.md)
- [ADR-011: Persistent Data Partition](docs/adr/ADR-011-persistent-data-partition.md)
- [ADR-012: Embedded Security and Hardening](docs/adr/ADR-012-embedded-security-and-hardening.md)
- [ADR-013: Supervisor and App Sandboxing](docs/adr/ADR-013-supervisor-and-app-sandboxing.md)

---

## 📄 License

Licensed under the MIT License. See [LICENSE](LICENSE).
