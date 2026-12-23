-- v0.78.0 — SQLite migration.
--
-- Frozen once tagged, like every migration: a later change goes in 067.
--
--   SECTION: agent-description   agents.description

-- ==========================================================================
-- SECTION: agent-description
-- ==========================================================================
-- What an agent says it is, in the first message of each connection: device
-- (hardware model), software, checkTypes and capabilities. Both lists are closed.
-- null: an agent that predates the description. Its version is in workers.version.
alter table agents add column description text;
