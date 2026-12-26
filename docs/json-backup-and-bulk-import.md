# JSON backup and bulk import

Domus provides JSON backup/import in the management views for the principal user-managed records.

## Export/import coverage

| Area | Exported data |
| --- | --- |
| Areas | Areas and hierarchy references |
| Automations and scenes | Definitions, triggers, conditions and actions |
| Helpers | Re-creatable helper configuration (not runtime internals) |
| Zones | Zones, tracked-person configuration (not live coordinates) and vacation simulation actions |
| Devices | Manually discovered device records only |
| Templates | Template entity definitions |
| Floorplans | Floors, entity markers and browser-local room layouts |
| Dashboards | Dashboard profiles and widget layouts |
| Pantry | Stock items, recipes, ingredients and meal plans |
| Shopping | Shopping list records |
| Finance | Expenses and all budget targets |
| Chores | Tasks and recurrence configuration |
| Medicines | Package inventory and therapy schedules |

## Import semantics

- A record with an existing stable ID is updated where the entity supports updates.
- A natural-key duplicate with a different ID is skipped rather than duplicated.
- New records are created through the same validated CRUD API used by the normal UI.
- Invalid records are reported individually; successful rows are not rolled back because another row failed.
- Generic frontend imports accept up to 500 records. Backend finance/helper/pantry/shopping batches are sent in chunks of at most 100 records.
- Import does not delete records merely because they are absent from a backup. Deletion remains an explicit CRUD action.

## Deliberate exclusions

- Integration credentials, API tokens, encryption material and kiosk PINs are not exported.
- Family accounts, invite tokens and authentication data are not portable application records.
- Device entities owned by adapters, live entity state, logs, audit trails, notification deliveries and therapy-intake events are provider/runtime/event data, not ordinary CRUD backup records.
- Adapter-owned devices must be removed through their owning integration. Only manually discovered device records can be edited/deleted through the device registry API.
- Browser-local floorplan room layouts are included in floorplan exports; they are stored locally by the browser rather than in SQLite.

## Barcode, QR, NFC and RFID

The pantry scanner accepts QR and supported linear barcodes through the camera, NDEF text/URL records through Web NFC, and keyboard-wedge readers over USB/Bluetooth. Web NFC does not expose a raw RFID UID; a reader that types the UID into the manual code field is required for raw-UID workflows.

Stock intake uses a canonical identity key and a database transaction. A repeated code/lot identity increments the existing quantity; different expiry dates or storage locations remain separate lots. A code reused with an incompatible unit of measure is rejected with HTTP 409.
