# Domus 🏠

> A local-first, self-hosted, privacy-oriented smart-home hub designed for Raspberry Pi 4.

Domus brings automations, devices, energy, household workflows and home records together. The core runs on the local network; cloud services are optional and require explicit configuration.

## Highlights

- Local automations with triggers, conditions, actions, scenes and non-destructive simulation.
- Devices and integrations through MQTT, Zigbee2MQTT, ESPHome, LAN discovery and adapters for supported providers.
- Energy and climate history, tariffs, flexible loads and room analysis; estimates are kept distinct from verified data.
- Household management with roles, invitations, chores, maintenance, notifications and audit records.
- Pantry and cookbook with JSON recipe import, meal planning, missing-ingredient analysis and shopping-list workflows.
- Medicine cabinet and therapies with expiry tracking and an organizational intake log.
- Server-side pagination for recipes, pantry inventory, medicines, expenses, chores and audit records: 10, 25 or 100 rows per page.
- Responsive, multilingual UI in Italian, English, French, Spanish, German and Russian.
- PWA and companion apps for mobile access and control.

Hardware-, provider-, credential- or AI-model-dependent features become available only after the required configuration. Review each feature's capability notes before relying on automatic actuation.

## Quick installation

### Linux / Raspberry Pi OS

    git clone https://github.com/domus-hub/domus.git
    cd domus
    sudo ./deployments/scripts/install.sh

The installer provisions the service account, directories, systemd unit and VAPID keys for Web Push. The web interface listens on port 8080.

### Docker Compose

    docker compose -f deployments/docker/docker-compose.yml up -d --build

Open http://localhost:8080.

### Local development

Requirements: Go 1.23+ and Node.js 20+.

    make run
    # In a second terminal:
    cd web && npm install && npm run dev

Frontend: http://localhost:5173 · Backend: http://localhost:8080.

## Large collections and meal planning

The Cookbook, Pantry, Medicines, Expenses, Chores and Audit views load bounded pages. Choose 10, 25 or 100 rows; supported searches and filters are applied server-side. The meal planner does not load the full cookbook when opened: recipe search starts after two characters, waits 250 ms after typing stops and returns at most ten matches. On narrow screens the recipe grid becomes a single column and card actions stack vertically.

## Languages and documentation

The web interface supports six languages: Italian, English, French, Spanish, German and Russian. The selected language is persisted in the browser.

| Language | README | Quick start |
|---|---|---|
| English | [README.md](README.md) | [QUICK-START.en.md](docs/QUICK-START.en.md) |
| Italiano | [README.it.md](README.it.md) | [QUICK-START.md](docs/QUICK-START.md) |
| Français | [README.fr.md](README.fr.md) | [QUICK-START.fr.md](docs/QUICK-START.fr.md) |
| Español | [README.es.md](README.es.md) | [QUICK-START.es.md](docs/QUICK-START.es.md) |
| Deutsch | [README.de.md](README.de.md) | [QUICK-START.de.md](docs/QUICK-START.de.md) |
| Русский | [README.ru.md](README.ru.md) | [QUICK-START.ru.md](docs/QUICK-START.ru.md) |

- [Documentation index](docs/README.md)
- [Full user manual (Italian)](docs/USER-MANUAL.md)
- [Pagination API contract](docs/PAGINATION.md)
- [Recipe import JSON Schema](docs/schemas/recipe-import-v1.schema.json) and [example](docs/examples/recipe-import.example.json)
- [Interactive API docs](http://localhost:8080/docs) and [OpenAPI document](docs/openapi/domus.yaml)

Quick-start guides are available in all UI languages. The detailed manual and architecture documents remain in the language stated by each file; the in-app guide and tour are available in all six languages.

## Tests

    go test ./...
    cd web && npm run test:run
    npm run build

Domus is licensed under MIT. See [CHANGELOG.md](CHANGELOG.md) and [docs/operations/phase-0-reliability.md](docs/operations/phase-0-reliability.md) for recent changes and known limitations.
