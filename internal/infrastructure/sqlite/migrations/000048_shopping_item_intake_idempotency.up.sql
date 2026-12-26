-- Canonical identity index for idempotent shopping-list additions.
-- Existing rows are indexed by NewShoppingRepository after it ensures the
-- optional supermarket column exists (legacy databases add it at startup).
CREATE TABLE IF NOT EXISTS shopping_item_intake_keys (
    identity_key TEXT PRIMARY KEY,
    shopping_item_id TEXT NOT NULL UNIQUE REFERENCES shopping_items(id) ON DELETE CASCADE
);
