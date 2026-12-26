-- v0.79.0 — postgres migration.
--
-- Plain (non-.tx) file on purpose: DROP INDEX CONCURRENTLY cannot run inside a
-- transaction. Dropping concurrently does not block the writes to `checks`,
-- which every result updates.
--
--   SECTION: drop-checks-freshness-index   idx_checks_freshness

-- ==========================================================================
-- SECTION: drop-checks-freshness-index
-- ==========================================================================
-- Every result updates checks.last_result_at. While that column was indexed,
-- PostgreSQL could not update the row in place (HOT) and wrote a new entry in
-- every index of the table. The only reader of the index is the freshness
-- sweep, once a minute, and scanning `checks` is enough for it.
drop index concurrently if exists idx_checks_freshness;
