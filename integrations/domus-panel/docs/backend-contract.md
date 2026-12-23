# Domus backend contract for the panel

This document records only routes and payloads verified in the Domus backend source. Check the current server router before implementing each client call.

## Entity discovery

GET /api/v1/entities

Optional query parameters supported by EntityHandler.List:
- domain
- area_id
- device_id
- writable (boolean)

The response is a JSON array of entity objects. The domain model currently exposes:
- id: string
- entity_key: string
- domain: string
- name: string
- writable: boolean
- state: string (JSON representation)
- attributes: string (JSON representation)
- available: boolean
- area_id: string
- last_changed_at / last_updated_at: timestamps

Do not assume state and attributes are JSON objects: both are strings in the current Go domain model and may need a second JSON parse.

## Entity detail

GET /api/v1/entities/{id}

The handler resolves either the entity UUID or entity_key.

## Entity command

POST /api/v1/entities/{id}/command

Request:
    {"service":"light.turn_on","params":{"brightness":180}}

The handler validates writability, user access and domain/service compatibility. It publishes a CommandRequested event and returns HTTP 202. HTTP 202 means accepted for dispatch; the client must wait for a later state update or poll the entity before presenting the new state as confirmed.

## Native login

POST /api/v1/auth/login

Header:
    X-Domus-Auth-Mode: bearer

JSON request:
    {"username":"panel-user","password":"...","two_factor_code":"..."}

The login handler includes a session token in JSON only when the native-client header explicitly requests Bearer mode. Accounts with 2FA require the second factor. Do not log request or response credentials.

## Transport and session handling

- Use HTTPS and validate the server certificate.
- Send Authorization: Bearer <token> on authenticated API requests.
- Never put a token in a URL.
- Treat 401 as an expired/revoked session and return to the pairing/login flow.
- Treat 403 as an authorization failure, not a transient network error.
- Keep secrets out of serial logs.

## Not yet specified here

The exact WebSocket event envelope and any panel-specific pairing API must be verified before implementation. The first firmware milestone should use REST polling for entity state, with a bounded polling interval and backoff.
