-- Store WebDAV/S3 credentials and backup passphrase encrypted at rest.
ALTER TABLE remote_backup_configs
    ADD COLUMN credentials_encrypted TEXT NOT NULL DEFAULT '';
-- Allow administrators to select the recurring backup interval in minutes.
ALTER TABLE remote_backup_configs
    ADD COLUMN interval_minutes INTEGER NOT NULL DEFAULT 1440
    CHECK (interval_minutes >= 5 AND interval_minutes <= 525600);
