-- v0.78.0 — postgres migration (second file of the release).
--
-- Plain (non-.tx) file on purpose: CREATE INDEX CONCURRENTLY cannot run inside a
-- transaction, so each statement is split (--bun:split) and runs in autocommit.
-- Building concurrently keeps `results`, the hottest insert table, writable.
--
--   SECTION: recent-failures-index   results_raw_failed_idx (spec 2026-12-24-01)

-- ==========================================================================
-- SECTION: recent-failures-index
-- ==========================================================================
-- The dashboard "Recent failures" card (ListRecentFailures) reads the failed
-- runs of an org: down (4), timeout (5) and error (6). Partial on those only,
-- so it stays small. A failed concurrent build leaves an INVALID index behind,
-- which `if not exists` would keep: drop first so a rerun rebuilds it.
drop index concurrently if exists results_raw_failed_idx;
--bun:split
create index concurrently if not exists results_raw_failed_idx
    on results (organization_uid, check_uid, period_start desc) include (uid, maintenance)
    where period_type = 'raw' and status in (4, 5, 6);
