DROP INDEX IF EXISTS idx_media_players_endpoint;

ALTER TABLE media_players DROP COLUMN current_url;
ALTER TABLE media_players DROP COLUMN endpoint;
