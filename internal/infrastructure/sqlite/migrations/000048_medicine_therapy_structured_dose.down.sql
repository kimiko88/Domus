-- Migration 000048 down: remove structured medicine therapy dosage.
ALTER TABLE medicine_therapies DROP COLUMN dose_unit;
ALTER TABLE medicine_therapies DROP COLUMN dose_quantity;
