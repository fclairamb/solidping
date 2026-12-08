-- v0.66.0 — sqlite migration.
--
--   SECTION: scheduling-review   checks.phase_offset_seconds and the check worker capacity (spec 2026-12-08-01)
--
-- A file of its own rather than a section of 052: 052 is re-run whole by its
-- backfill test, and SQLite has no "add column if not exists".

-- ==========================================================================
-- SECTION: scheduling-review (spec 2026-12-08-01)
-- ==========================================================================
alter table checks add column phase_offset_seconds integer;
alter table checks add column phase_offset_moved_at text;

alter table workers add column pool_size integer;
alter table workers add column fast_lane_reserved integer;
alter table workers add column max_pool_hint integer;
