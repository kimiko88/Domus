-- Per-account opt-in for medication-taking reminder notifications.
ALTER TABLE web_push_preferences
    ADD COLUMN medicine_intake_alerts INTEGER NOT NULL DEFAULT 1
    CHECK (medicine_intake_alerts IN (0, 1));
