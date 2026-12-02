-- v0.63.0 — postgres migration.
--
-- Plain (non-.tx) file on purpose: CREATE INDEX CONCURRENTLY cannot run inside a
-- transaction, so each statement is split (--bun:split) and runs in autocommit.
-- Building concurrently keeps `results`, the hottest insert table, writable.
--
--   SECTION: org-availability-indexes   results_raw_org_period_idx / results_aggregated_org_period_idx (fclairamb/solidping-business#140)

-- ==========================================================================
-- SECTION: org-availability-indexes
-- ==========================================================================
-- An org-wide time range (the dashboard availability KPI) cannot use the
-- (organization_uid, check_uid, period_start) indexes: check_uid sits before the
-- time column. These two put the time column right after the org and carry the
-- columns the aggregate reads, so the query is an index-only scan.
-- A failed concurrent build leaves an INVALID index behind, which `if not exists`
-- would keep: drop first so a rerun rebuilds it.
drop index concurrently if exists results_raw_org_period_idx;
--bun:split
create index concurrently if not exists results_raw_org_period_idx
    on results (organization_uid, period_start) include (status)
    where period_type = 'raw';
--bun:split
drop index concurrently if exists results_aggregated_org_period_idx;
--bun:split
create index concurrently if not exists results_aggregated_org_period_idx
    on results (organization_uid, period_start) include (successful_checks, total_checks)
    where period_type != 'raw';
