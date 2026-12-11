-- v0.68.0 — sqlite migration.
--
--   SECTION: agent-parameters   agents.parameters, workers.parameters (spec 2026-12-10-02)
--   SECTION: status-page-refresh-interval   status_pages.refresh_interval_seconds (spec 2026-12-12-01)

-- ==========================================================================
-- SECTION: agent-parameters
-- ==========================================================================
alter table agents add column parameters text; -- JSON, set-parameter frame, e.g. {"maxIdleSeconds":180}. NULL = none
alter table workers add column parameters text; -- copy of agents.parameters for an agent's worker row. NULL = none

-- ==========================================================================
-- SECTION: status-page-refresh-interval
-- ==========================================================================
alter table status_pages add column refresh_interval_seconds integer not null default 30; -- public refresh interval, 0 = off
