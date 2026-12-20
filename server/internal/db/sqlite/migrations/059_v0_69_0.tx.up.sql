-- v0.69.0 — sqlite migration.
--
--   SECTION: status-page-refresh-interval   status_pages.refresh_interval_seconds (spec 2026-12-12-01)
--   SECTION: check-jobs-sticky-worker       check_jobs.sticky_worker_uid (spec 2026-12-13-07)

-- ==========================================================================
-- SECTION: status-page-refresh-interval
-- ==========================================================================
alter table status_pages add column refresh_interval_seconds integer not null default 30; -- public refresh interval, 0 = off

-- ==========================================================================
-- SECTION: check-jobs-sticky-worker
-- ==========================================================================
alter table check_jobs add column sticky_worker_uid text references workers(uid) on delete set null; -- worker holding the kept connection of a broker check, NULL for every other job
create index if not exists check_jobs_sticky_worker_idx
  on check_jobs (sticky_worker_uid) where sticky_worker_uid is not null;
