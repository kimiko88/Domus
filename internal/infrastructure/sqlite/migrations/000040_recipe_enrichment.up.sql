-- Migration 000040: recipe allergens, nutrition, storage, tags, personal notes and substitutions.
ALTER TABLE recipes ADD COLUMN allergens_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE recipes ADD COLUMN nutrition_json TEXT;
ALTER TABLE recipes ADD COLUMN storage_json TEXT;
ALTER TABLE recipes ADD COLUMN tags_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE recipes ADD COLUMN prep_ahead_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE recipes ADD COLUMN personal_notes TEXT NOT NULL DEFAULT '';
ALTER TABLE recipes ADD COLUMN family_rating REAL NOT NULL DEFAULT 0;
ALTER TABLE recipe_ingredients ADD COLUMN allergens_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE recipe_ingredients ADD COLUMN substitutions_json TEXT NOT NULL DEFAULT '[]';
