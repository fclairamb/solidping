-- v0.78.0 — Postgres migration.
--
-- Frozen once tagged, like every migration: a later change goes in 067.
--
--   SECTION: agent-capabilities   agents.capabilities

-- ==========================================================================
-- SECTION: agent-capabilities
-- ==========================================================================
-- An agent that is not the usual SolidPing binary (an ESP32 board) declares what
-- it can do when it enrolls.
alter table agents add column if not exists capabilities text[];

--bun:split

comment on column agents.capabilities is
  'What the agent declared it can do. NULL = nothing declared: the usual SolidPing agent, which can do everything. Otherwise a closed set: a name that is not in it is something the agent cannot do.';