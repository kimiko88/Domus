-- Migration 000045: tamper-evident audit log (SEC-18). Each new entry
-- carries prev_hash/entry_hash forming a SHA-256 hash chain; retention
-- purge records a checkpoint anchor so the remaining chain still
-- verifies. Pre-existing rows keep empty hashes (legacy prefix).
ALTER TABLE audit_log ADD COLUMN prev_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE audit_log ADD COLUMN entry_hash TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS audit_chain_checkpoint (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    last_purged_hash TEXT NOT NULL,
    purged_count INTEGER NOT NULL DEFAULT 0,
    updated_at TEXT NOT NULL
);
