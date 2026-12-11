-- Persist household treatment plans and one auditable event per scheduled dose.
CREATE TABLE IF NOT EXISTS medicine_regimens (
    id TEXT PRIMARY KEY,
    medicine_id TEXT NOT NULL REFERENCES medicines(id) ON DELETE CASCADE,
    patient_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_by_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    starts_on TEXT NOT NULL,
    ends_on TEXT,
    dose_amount REAL NOT NULL CHECK (dose_amount > 0),
    dose_unit TEXT NOT NULL,
    schedule_json TEXT NOT NULL,
    notes TEXT NOT NULL DEFAULT '',
    delivery_scope TEXT NOT NULL DEFAULT 'patient' CHECK (delivery_scope IN ('patient', 'household')),
    timezone TEXT NOT NULL DEFAULT 'UTC',
    active INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    CHECK (ends_on IS NULL OR ends_on >= starts_on)
);

CREATE INDEX IF NOT EXISTS idx_medicine_regimens_active
    ON medicine_regimens(active, starts_on, ends_on);
CREATE INDEX IF NOT EXISTS idx_medicine_regimens_patient
    ON medicine_regimens(patient_user_id, active);

CREATE TABLE IF NOT EXISTS medicine_intakes (
    id TEXT PRIMARY KEY,
    regimen_id TEXT REFERENCES medicine_regimens(id) ON DELETE SET NULL,
    medicine_id TEXT REFERENCES medicines(id) ON DELETE SET NULL,
    medicine_name TEXT NOT NULL DEFAULT '',
    patient_user_id TEXT REFERENCES users(id) ON DELETE SET NULL,
    patient_username TEXT NOT NULL DEFAULT '',
    due_at TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'taken', 'not_taken')),
    amount REAL NOT NULL CHECK (amount > 0),
    unit TEXT NOT NULL,
    confirmed_by_user_id TEXT REFERENCES users(id) ON DELETE SET NULL,
    confirmed_by_username TEXT NOT NULL DEFAULT '',
    confirmed_at TEXT,
    notes TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    UNIQUE(regimen_id, due_at)
);

CREATE INDEX IF NOT EXISTS idx_medicine_intakes_due
    ON medicine_intakes(status, due_at);
CREATE INDEX IF NOT EXISTS idx_medicine_intakes_patient
    ON medicine_intakes(patient_user_id, due_at DESC);
