-- Per-member opt-in for scheduled home maintenance reminders.
ALTER TABLE web_push_preferences
    ADD COLUMN maintenance_alerts INTEGER NOT NULL DEFAULT 1;
