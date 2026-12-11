-- Migration 000033: Scheduled family medication therapies and per-dose acknowledgements.
CREATE TABLE IF NOT EXISTS medicine_therapies (
    id TEXT PRIMARY KEY,
    medicine_id TEXT NOT NULL REFERENCES medicines(id) ON DELETE CASCADE,
    assigned_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    dose TEXT NOT NULL,
    instructions TEXT NOT NULL DEFAULT '',
    times_json TEXT NOT NULL,
    start_date TEXT NOT NULL,
    end_date TEXT NOT NULL,
    notify_family INTEGER NOT NULL DEFAULT 0 CHECK (notify_family IN (0, 1)),
    active INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    created_by TEXT REFERENCES users(id) ON DELETE SET NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    CHECK (length(dose) BETWEEN 1 AND 120),
    CHECK (end_date >= start_date)
);

CREATE INDEX IF NOT EXISTS idx_medicine_therapies_active_dates
    ON medicine_therapies(active, start_date, end_date);
CREATE INDEX IF NOT EXISTS idx_medicine_therapies_assigned
    ON medicine_therapies(assigned_user_id, active);
CREATE INDEX IF NOT EXISTS idx_medicine_therapies_medicine
    ON medicine_therapies(medicine_id);

CREATE TABLE IF NOT EXISTS medicine_therapy_intakes (
    id TEXT PRIMARY KEY,
    therapy_id TEXT NOT NULL REFERENCES medicine_therapies(id) ON DELETE CASCADE,
    scheduled_date TEXT NOT NULL,
    scheduled_time TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'taken', 'not_taken')),
    handled_by_user_id TEXT REFERENCES users(id) ON DELETE SET NULL,
    handled_at TEXT,
    created_at TEXT NOT NULL,
    UNIQUE (therapy_id, scheduled_date, scheduled_time)
);

CREATE INDEX IF NOT EXISTS idx_medicine_therapy_intakes_date
    ON medicine_therapy_intakes(scheduled_date DESC, scheduled_time DESC);
