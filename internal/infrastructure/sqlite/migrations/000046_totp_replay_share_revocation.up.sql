-- Migration 000046: TOTP anti-replay (SEC-12) and dashboard share-token
-- revocation (SEC-16).
ALTER TABLE user_two_factor ADD COLUMN last_totp_step INTEGER NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS share_token_revocations (
    jti TEXT PRIMARY KEY,
    dashboard_id TEXT NOT NULL,
    revoked_at TEXT NOT NULL,
    expires_at TEXT NOT NULL
);
