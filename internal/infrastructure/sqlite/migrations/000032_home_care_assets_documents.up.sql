-- 000032_home_care_assets_documents.up.sql
-- Household installations, maintenance history, document vault and utility meter history.

CREATE TABLE IF NOT EXISTS home_assets (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    category TEXT NOT NULL,
    manufacturer TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL DEFAULT '',
    serial_number TEXT NOT NULL DEFAULT '',
    location TEXT NOT NULL DEFAULT '',
    area_id TEXT NOT NULL DEFAULT '',
    device_id TEXT NOT NULL DEFAULT '',
    installer TEXT NOT NULL DEFAULT '',
    installed_at TEXT,
    purchased_at TEXT,
    warranty_until TEXT,
    expected_life_years INTEGER NOT NULL DEFAULT 0,
    notes TEXT NOT NULL DEFAULT '',
    active INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_home_assets_category_active ON home_assets(category, active);
CREATE INDEX IF NOT EXISTS idx_home_assets_warranty ON home_assets(warranty_until);

CREATE TABLE IF NOT EXISTS home_maintenance (
    id TEXT PRIMARY KEY,
    asset_id TEXT REFERENCES home_assets(id) ON DELETE SET NULL,
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    kind TEXT NOT NULL DEFAULT 'inspection',
    due_at TEXT,
    completed_at TEXT,
    provider TEXT NOT NULL DEFAULT '',
    cost_eur REAL NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'planned',
    recurrence TEXT NOT NULL DEFAULT 'none',
    chore_id TEXT NOT NULL DEFAULT '',
    appointment_at TEXT,
    calendar_event_id TEXT NOT NULL DEFAULT '',
    purchase_item TEXT NOT NULL DEFAULT '',
    shopping_item_id TEXT NOT NULL DEFAULT '',
    source_type TEXT NOT NULL DEFAULT '',
    source_id TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_home_maintenance_due ON home_maintenance(status, due_at);
CREATE INDEX IF NOT EXISTS idx_home_maintenance_asset ON home_maintenance(asset_id, due_at);
CREATE INDEX IF NOT EXISTS idx_home_maintenance_chore ON home_maintenance(chore_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_home_maintenance_source
    ON home_maintenance(source_type, source_id)
    WHERE source_type <> '' AND source_id <> '';

CREATE TABLE IF NOT EXISTS home_documents (
    id TEXT PRIMARY KEY,
    asset_id TEXT REFERENCES home_assets(id) ON DELETE SET NULL,
    maintenance_id TEXT REFERENCES home_maintenance(id) ON DELETE SET NULL,
    title TEXT NOT NULL,
    category TEXT NOT NULL,
    filename TEXT NOT NULL,
    content_type TEXT NOT NULL,
    size_bytes INTEGER NOT NULL,
    sha256 TEXT NOT NULL,
    content BLOB NOT NULL,
    content_encrypted INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_home_documents_asset ON home_documents(asset_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_home_documents_maintenance ON home_documents(maintenance_id, created_at DESC);

CREATE TABLE IF NOT EXISTS energy_utility_meter_readings (
    id TEXT PRIMARY KEY,
    meter_id TEXT NOT NULL REFERENCES energy_utility_meters(id) ON DELETE CASCADE,
    reading REAL NOT NULL,
    consumption_delta REAL NOT NULL DEFAULT 0,
    cost_eur REAL NOT NULL DEFAULT 0,
    unit TEXT NOT NULL,
    recorded_at TEXT NOT NULL,
    reset_detected INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_meter_readings_meter_time
    ON energy_utility_meter_readings(meter_id, recorded_at DESC);
