-- v0.78.0 — SQLite migration.
--
-- Frozen once tagged, like every migration: a later change goes in 067.
--
--   SECTION: agent-capabilities   agents.capabilities

-- ==========================================================================
-- SECTION: agent-capabilities
-- ==========================================================================
-- An agent that is not the usual SolidPing binary (an ESP32 board) declares what
-- it can do when it enrolls. JSON array; null = nothing declared: the usual agent,
-- which can do everything. Otherwise a closed set.
alter table agents add column capabilities text;
