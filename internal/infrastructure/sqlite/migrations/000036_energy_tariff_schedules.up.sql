-- Complete, explicitly sourced daily tariff curves imported from energy providers.
CREATE TABLE IF NOT EXISTS energy_tariff_schedules (
    schedule_date TEXT PRIMARY KEY,
    source TEXT NOT NULL,
    schedule_json BLOB NOT NULL,
    updated_at TEXT NOT NULL
);
