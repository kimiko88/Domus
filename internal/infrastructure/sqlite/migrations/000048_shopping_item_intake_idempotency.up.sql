-- Canonical identity index for idempotent shopping-list additions.
CREATE TABLE IF NOT EXISTS shopping_item_intake_keys (
    identity_key TEXT PRIMARY KEY,
    shopping_item_id TEXT NOT NULL UNIQUE REFERENCES shopping_items(id) ON DELETE CASCADE
);

-- Adopt the oldest active record for each product/category/store identity.
INSERT OR IGNORE INTO shopping_item_intake_keys (identity_key, shopping_item_id)
SELECT
    LOWER(TRIM(name)) || '|' || category || '|' || LOWER(TRIM(COALESCE(supermarket, ''))),
    id
FROM shopping_items
WHERE completed = 0
ORDER BY created_at ASC, id ASC;
