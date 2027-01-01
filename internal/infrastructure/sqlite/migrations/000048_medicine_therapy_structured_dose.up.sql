-- Migration 000048: Structured medicine therapy dosage, linked to package inventory units.
ALTER TABLE medicine_therapies
    ADD COLUMN dose_quantity REAL NOT NULL DEFAULT 0
    CHECK (dose_quantity >= 0);

ALTER TABLE medicine_therapies
    ADD COLUMN dose_unit TEXT NOT NULL DEFAULT '';
