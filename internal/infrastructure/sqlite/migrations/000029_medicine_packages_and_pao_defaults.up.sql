-- Track individual bottles/packages and reusable PAO defaults by normalized medicine name.
ALTER TABLE medicines ADD COLUMN package_group_id TEXT NOT NULL DEFAULT '';
ALTER TABLE medicines ADD COLUMN package_number INTEGER NOT NULL DEFAULT 1 CHECK (package_number >= 1);
ALTER TABLE medicines ADD COLUMN package_total INTEGER NOT NULL DEFAULT 1 CHECK (package_total >= 1);
CREATE INDEX IF NOT EXISTS idx_medicines_package_group ON medicines(package_group_id, package_number);

CREATE TABLE IF NOT EXISTS medicine_pao_defaults (
    name_key TEXT PRIMARY KEY,
    display_name TEXT NOT NULL,
    pao_days INTEGER NOT NULL CHECK (pao_days >= 0),
    updated_at TEXT NOT NULL
);
