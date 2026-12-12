-- Migration 000042: Link prepared leftovers to the source recipe.
ALTER TABLE pantry_items ADD COLUMN source_recipe_id TEXT REFERENCES recipes(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_pantry_items_source_recipe_id ON pantry_items(source_recipe_id);
