-- Store WebDAV/S3 credentials and backup passphrase encrypted at rest.
ALTER TABLE remote_backup_configs
    ADD COLUMN credentials_encrypted TEXT NOT NULL DEFAULT '';
