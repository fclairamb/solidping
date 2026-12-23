-- v0.78.0 — Postgres migration.
--
-- Frozen once tagged, like every migration: a later change goes in 067.
--
--   SECTION: agent-devices   agents.device

-- ==========================================================================
-- SECTION: agent-devices
-- ==========================================================================
-- Small boards (ESP32) enroll with a device code and hold no sealing key.
alter table agents add column if not exists device boolean not null default false;

--bun:split

comment on column agents.device is 'True for a small board enrolled with a device code: it holds no sealing key, runs no check that has stored credentials, and its version is its own firmware''s.';
