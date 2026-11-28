-- v0.58.0 — postgres migration.
--
--   SECTION: results-archived   results.archived, "there is archived detail under this bucket"

-- ==========================================================================
-- SECTION: results-archived
-- ==========================================================================
-- Read-back of the result archive (spec 2026-11-28-02). Set on a rollup row
-- (hour, day, month) by the compaction that writes it; raw rows leave it NULL.
-- Never backfilled: NULL means "compacted before the column existed".
alter table results add column if not exists archived boolean;

--bun:split

comment on column results.archived is
  'Rollup rows only. true: detail was archived under this bucket; false: compacted with archiving off; NULL: compacted before the column existed (the reader probes the storage).';
