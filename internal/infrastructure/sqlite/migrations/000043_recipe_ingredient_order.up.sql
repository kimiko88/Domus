-- Migration 000043: preserve the declared ingredient order in recipe cards and cooking mode.
ALTER TABLE recipe_ingredients ADD COLUMN position INTEGER NOT NULL DEFAULT 0;

-- Existing rows have no recoverable insertion-order metadata; retain their previous
-- deterministic display order while assigning contiguous positions for future updates.
UPDATE recipe_ingredients AS current
SET position = (
    SELECT COUNT(*)
    FROM recipe_ingredients AS previous
    WHERE previous.recipe_id = current.recipe_id
      AND previous.id < current.id
);
CREATE INDEX IF NOT EXISTS idx_recipe_ingredients_recipe_position
    ON recipe_ingredients(recipe_id, position, id);
