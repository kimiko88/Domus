-- Snapshot household visibility on every scheduled intake so old reminder links
-- remain safely scoped after a regimen is paused or deleted.
ALTER TABLE medicine_intakes
    ADD COLUMN delivery_scope TEXT NOT NULL DEFAULT 'patient'
    CHECK (delivery_scope IN ('patient', 'household'));
