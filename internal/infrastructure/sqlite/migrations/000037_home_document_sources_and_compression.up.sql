ALTER TABLE home_documents
    ADD COLUMN stored_size_bytes INTEGER NOT NULL DEFAULT 0;

ALTER TABLE home_documents
    ADD COLUMN content_encoding TEXT NOT NULL DEFAULT 'identity';

ALTER TABLE home_documents
    ADD COLUMN source_url TEXT;

UPDATE home_documents
SET stored_size_bytes = length(content)
WHERE stored_size_bytes = 0;
