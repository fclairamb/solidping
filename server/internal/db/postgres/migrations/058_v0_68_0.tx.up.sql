-- v0.68.0 — postgres migration.
--
--   SECTION: agent-parameters   agents.parameters, workers.parameters (spec 2026-12-10-02)

-- ==========================================================================
-- SECTION: agent-parameters
-- ==========================================================================
alter table agents add column if not exists parameters jsonb;
comment on column agents.parameters is 'Connection parameters the agent set with the set-parameter frame, e.g. {"maxIdleSeconds":180}: the longest silence on its connection, the agent counting as offline after max(5 min, 5 x it). NULL = none (legacy 25 s keepalive).';
alter table workers add column if not exists parameters jsonb;
comment on column workers.parameters is 'Copy of agents.parameters for an agent''s worker row, so worker liveness follows the idle window. NULL = none (5-minute liveness window).';
