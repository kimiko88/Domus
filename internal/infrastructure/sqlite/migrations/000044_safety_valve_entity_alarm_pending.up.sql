-- Migration 000044: bind SafeStop valves to a real controllable entity and
-- persist alarm pending (entry/exit delay) deadlines across restarts.
-- Existing safety_valves rows get an empty entity_key: they have no actuator
-- bound and SafeStop reports them degraded / fails closed until re-registered
-- with an entity_key.
ALTER TABLE safety_valves ADD COLUMN entity_key TEXT NOT NULL DEFAULT '';

ALTER TABLE alarm_control_panels ADD COLUMN pending_ends_at TIMESTAMP;
ALTER TABLE alarm_control_panels ADD COLUMN pending_target_state TEXT NOT NULL DEFAULT '';
