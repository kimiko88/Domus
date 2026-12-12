-- Prevent new recipe titles that collide after case and outer-whitespace normalization.
-- Existing duplicates are intentionally preserved so upgrades never fail on legacy data.
CREATE INDEX IF NOT EXISTS idx_recipes_title_normalized
    ON recipes(lower(trim(title)));

CREATE TRIGGER IF NOT EXISTS trg_recipes_unique_title_insert
BEFORE INSERT ON recipes
WHEN EXISTS (
    SELECT 1 FROM recipes
    WHERE lower(trim(title)) = lower(trim(NEW.title))
)
BEGIN
    SELECT RAISE(ABORT, 'duplicate_recipe_title');
END;

CREATE TRIGGER IF NOT EXISTS trg_recipes_unique_title_update
BEFORE UPDATE OF title ON recipes
WHEN lower(trim(NEW.title)) <> lower(trim(OLD.title))
 AND EXISTS (
    SELECT 1 FROM recipes
    WHERE id <> OLD.id
      AND lower(trim(title)) = lower(trim(NEW.title))
)
BEGIN
    SELECT RAISE(ABORT, 'duplicate_recipe_title');
END;
