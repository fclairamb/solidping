-- v0.58.0 — sqlite migration.
--
--   SECTION: results-archived   results.archived, "there is archived detail under this bucket"

-- ==========================================================================
-- SECTION: results-archived
-- ==========================================================================
-- Rollup rows only; NULL on raw rows and on rows compacted before the column
-- existed (spec 2026-11-28-02). Never backfilled.
alter table results add column archived boolean;
