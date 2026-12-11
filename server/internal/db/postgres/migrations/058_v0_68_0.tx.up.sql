-- v0.68.0 — postgres migration.
--
--   SECTION: agent-parameters   agents.parameters, workers.parameters (spec 2026-12-10-02)
--   SECTION: status-page-refresh-interval   status_pages.refresh_interval_seconds (spec 2026-12-12-01)

-- ==========================================================================
-- SECTION: agent-parameters
-- ==========================================================================
alter table agents add column if not exists parameters jsonb;
comment on column agents.parameters is 'Connection parameters the agent set with the set-parameter frame, e.g. {"maxIdleSeconds":180}: the longest silence on its connection, the agent counting as offline after max(5 min, 5 x it). NULL = none (legacy 25 s keepalive).';
alter table workers add column if not exists parameters jsonb;
comment on column workers.parameters is 'Copy of agents.parameters for an agent''s worker row, so worker liveness follows the idle window. NULL = none (5-minute liveness window).';

-- ==========================================================================
-- SECTION: status-page-refresh-interval
-- ==========================================================================
alter table status_pages add column if not exists refresh_interval_seconds integer not null default 30;
comment on column status_pages.refresh_interval_seconds is 'How often the public page refreshes itself, in seconds. 0 = off. Allowed: 0, 15, 30, 60, 300.';
