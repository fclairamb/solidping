-- v0.66.0 — postgres migration.
--
--   SECTION: scheduling-review   checks.phase_offset_seconds and the check worker capacity (spec 2026-12-08-01)
--
-- A file of its own rather than a section of 052: 052 is re-run whole by its
-- backfill test, and SQLite has no "add column if not exists".

-- ==========================================================================
-- SECTION: scheduling-review (spec 2026-12-08-01)
-- ==========================================================================
alter table checks add column if not exists phase_offset_seconds integer;
alter table checks add column if not exists phase_offset_moved_at timestamptz;
comment on column checks.phase_offset_seconds is 'Phase of the check within its period, in seconds, set by the daily scheduling review to spread load. NULL: the phase is derived from a hash of the check uid.';
comment on column checks.phase_offset_moved_at is 'When the daily scheduling review last moved this check. NULL: never moved.';

alter table workers add column if not exists pool_size integer;
alter table workers add column if not exists fast_lane_reserved integer;
alter table workers add column if not exists max_pool_hint integer;
comment on column workers.pool_size is 'Runner slots of this check worker (server.check_worker.nb after defaulting). NULL: not reported (a deported agent, or a worker that predates the field).';
comment on column workers.fast_lane_reserved is 'Runner slots reserved for fast-lane checks on this worker. NULL: not reported.';
comment on column workers.max_pool_hint is 'Largest pool this worker''s memory limit allows, estimated by the worker. NULL: not reported or unknown memory limit.';
