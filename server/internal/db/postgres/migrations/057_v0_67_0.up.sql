-- v0.67.0 — postgres migration (second file of the release).
--
-- Plain (non-.tx) file on purpose: CREATE INDEX CONCURRENTLY cannot run inside a
-- transaction, so each statement is split (--bun:split) and runs in autocommit.
-- Building concurrently keeps `results`, the hottest insert table, writable.
--
--   SECTION: org-availability-maintenance-indexes   results_raw_org_maint_idx / results_aggregated_org_maint_idx (spec 2026-12-10-01)

-- ==========================================================================
-- SECTION: org-availability-maintenance-indexes
-- ==========================================================================
-- The dashboard availability KPI (GetOrgAvailability) now also returns the
-- share of each window recorded during an active maintenance window, so the
-- org's availability policy can leave it out. That subset is read by two
-- queries of its own, and these indexes make them index-only scans, like the
-- 048 indexes do for the totals. They are partial on maintenance rows only, so
-- they stay tiny next to the 048 ones.
-- A failed concurrent build leaves an INVALID index behind, which `if not exists`
-- would keep: drop first so a rerun rebuilds it.
drop index concurrently if exists results_raw_org_maint_idx;
--bun:split
create index concurrently if not exists results_raw_org_maint_idx
    on results (organization_uid, period_start) include (status)
    where period_type = 'raw' and maintenance and status not in (1, 2, 9);
--bun:split
drop index concurrently if exists results_aggregated_org_maint_idx;
--bun:split
create index concurrently if not exists results_aggregated_org_maint_idx
    on results (organization_uid, period_start) include (maintenance_successful_checks, maintenance_checks)
    where period_type != 'raw' and maintenance_checks > 0;
