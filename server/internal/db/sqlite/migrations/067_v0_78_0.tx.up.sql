-- v0.78.0 — SQLite migration (second file of the release).
--
--   SECTION: recent-failures-index   results_raw_failed_idx (spec 2026-12-24-01)

-- ==========================================================================
-- SECTION: recent-failures-index
-- ==========================================================================
-- The failed runs of an org, for the dashboard "Recent failures" card. SQLite
-- has no INCLUDE: uid and maintenance are trailing key columns. The queries
-- state period_type = 'raw' and status in (4, 5, 6) exactly as here.
create index if not exists results_raw_failed_idx
    on results (organization_uid, check_uid, period_start desc, uid, maintenance)
    where period_type = 'raw' and status in (4, 5, 6);
