-- v0.79.0 — SQLite migration.
--
--   SECTION: drop-checks-freshness-index   idx_checks_freshness

-- ==========================================================================
-- SECTION: drop-checks-freshness-index
-- ==========================================================================
-- Every result updates checks.last_result_at, and with it this index. Its only
-- reader is the freshness sweep, once a minute, and scanning `checks` is enough
-- for it.
drop index if exists idx_checks_freshness;
