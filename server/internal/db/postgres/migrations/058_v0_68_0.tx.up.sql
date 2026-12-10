-- v0.68.0 — postgres migration.
--
--   SECTION: agent-idle-window   agents.max_idle_seconds, workers.max_idle_seconds (spec 2026-12-10-02)

-- ==========================================================================
-- SECTION: agent-idle-window
-- ==========================================================================
alter table agents add column if not exists max_idle_seconds integer;
comment on column agents.max_idle_seconds is 'Idle window the agent set with set_parameter maxIdleSeconds: the longest silence on its connection. NULL = none (legacy 25 s keepalive). The agent counts as offline after max(5 min, 5 x this).';
alter table workers add column if not exists max_idle_seconds integer;
comment on column workers.max_idle_seconds is 'Copy of agents.max_idle_seconds for an agent''s worker row, so worker liveness follows it. NULL = none (5-minute liveness window).';
