-- Migration 000041: Persist acquisition cost per unit for stable recipe costing.
ALTER TABLE pantry_items ADD COLUMN unit_cost REAL NOT NULL DEFAULT 0;
UPDATE pantry_items
SET unit_cost = CASE WHEN quantity > 0 THEN cost / quantity ELSE 0 END
WHERE cost > 0 AND unit_cost = 0;
