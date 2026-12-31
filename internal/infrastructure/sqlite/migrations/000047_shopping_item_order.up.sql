ALTER TABLE shopping_items ADD COLUMN position INTEGER NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS idx_shopping_items_order
    ON shopping_items(completed, position, created_at);
