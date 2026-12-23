-- v0.78.0 — SQLite migration.
--
-- Frozen once tagged, like every migration: a later change goes in 067.
--
--   SECTION: agent-devices   agents.device

-- ==========================================================================
-- SECTION: agent-devices
-- ==========================================================================
-- Small boards (ESP32) enroll with a device code and hold no sealing key.
alter table agents add column device integer not null default 0; -- 1 = a small board enrolled with a device code: no sealing key, no check with stored credentials, own firmware version
