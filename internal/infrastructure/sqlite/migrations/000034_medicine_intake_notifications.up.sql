-- Migration 000034: Dedicated opt-in for medication intake reminders.
ALTER TABLE web_push_preferences
    ADD COLUMN medicine_intake_alerts INTEGER NOT NULL DEFAULT 1;
