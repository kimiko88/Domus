-- Migration 000039: Persist appliances and tools required by each recipe.
ALTER TABLE recipes ADD COLUMN appliances_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE recipes ADD COLUMN equipment_json TEXT NOT NULL DEFAULT '[]';
