ALTER TABLE media_players
    ADD COLUMN endpoint TEXT NOT NULL DEFAULT '';

ALTER TABLE media_players
    ADD COLUMN current_url TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_media_players_endpoint
    ON media_players(endpoint);
