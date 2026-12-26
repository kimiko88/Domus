-- Canonical identity index for idempotent pantry intake and scanned-code stock updates.
CREATE TABLE IF NOT EXISTS pantry_intake_keys (
    identity_key TEXT PRIMARY KEY,
    pantry_item_id TEXT NOT NULL UNIQUE REFERENCES pantry_items(id) ON DELETE CASCADE
);

-- Adopt existing barcode/name identities deterministically. Existing duplicate rows
-- are preserved; the oldest row owns the canonical key for future stock intake.
INSERT OR IGNORE INTO pantry_intake_keys (identity_key, pantry_item_id)
SELECT
    CASE
        WHEN barcode IS NOT NULL AND TRIM(barcode) <> '' THEN
            'code:' || LOWER(TRIM(barcode)) || '|' || unit || '|' || CASE LOWER(TRIM(COALESCE(location, ''))) WHEN 'dispensa' THEN 'pantry' WHEN 'frigo' THEN 'fridge' WHEN 'cantina' THEN 'cellar' ELSE LOWER(TRIM(COALESCE(location, ''))) END || '|' || COALESCE(expiration_date, '')
        ELSE
            'item:' || LOWER(TRIM(name)) || '|' || category || '|' || unit || '|' || CASE LOWER(TRIM(COALESCE(location, ''))) WHEN 'dispensa' THEN 'pantry' WHEN 'frigo' THEN 'fridge' WHEN 'cantina' THEN 'cellar' ELSE LOWER(TRIM(COALESCE(location, ''))) END || '|' || COALESCE(expiration_date, '')
    END,
    id
FROM pantry_items
ORDER BY created_at ASC, id ASC;
