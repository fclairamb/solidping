-- v0.68.0 — sqlite migration.
--
--   SECTION: agent-idle-window   agents.max_idle_seconds, workers.max_idle_seconds (spec 2026-12-10-02)

-- ==========================================================================
-- SECTION: agent-idle-window
-- ==========================================================================
alter table agents add column max_idle_seconds integer; -- set_parameter maxIdleSeconds. NULL = none
alter table workers add column max_idle_seconds integer; -- copy for an agent's worker row. NULL = none
