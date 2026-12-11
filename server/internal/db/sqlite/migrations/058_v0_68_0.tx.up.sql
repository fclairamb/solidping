-- v0.68.0 — sqlite migration.
--
--   SECTION: agent-parameters   agents.parameters, workers.parameters (spec 2026-12-10-02)

-- ==========================================================================
-- SECTION: agent-parameters
-- ==========================================================================
alter table agents add column parameters text; -- JSON, set-parameter frame, e.g. {"maxIdleSeconds":180}. NULL = none
alter table workers add column parameters text; -- copy of agents.parameters for an agent's worker row. NULL = none
