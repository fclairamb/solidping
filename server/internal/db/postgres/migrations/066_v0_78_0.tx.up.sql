-- v0.78.0 — Postgres migration.
--
-- Frozen once tagged, like every migration: a later change goes in 067.
--
--   SECTION: agent-description   agents.description

-- ==========================================================================
-- SECTION: agent-description
-- ==========================================================================
-- What an agent says it is, in the first message of each connection.
alter table agents add column if not exists description jsonb;

--bun:split

comment on column agents.description is
  'What the agent says it is: device (hardware model), software, checkTypes and capabilities. Both lists are closed: a name that is missing is something the agent cannot do. NULL = an agent that predates the description, which can do everything the usual agent does. Its version is in workers.version.';