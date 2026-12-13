-- v0.69.0 — postgres migration.
--
--   SECTION: status-page-refresh-interval   status_pages.refresh_interval_seconds (spec 2026-12-12-01)
--   SECTION: check-jobs-sticky-worker       check_jobs.sticky_worker_uid (spec 2026-12-13-07)

-- ==========================================================================
-- SECTION: status-page-refresh-interval
-- ==========================================================================
alter table status_pages add column if not exists refresh_interval_seconds integer not null default 30;
comment on column status_pages.refresh_interval_seconds is 'How often the public page refreshes itself, in seconds. 0 = off. Allowed: 0, 15, 30, 60, 300.';

-- ==========================================================================
-- SECTION: check-jobs-sticky-worker
-- ==========================================================================
alter table check_jobs
  add column if not exists sticky_worker_uid uuid references workers(uid) on delete set null;
comment on column check_jobs.sticky_worker_uid is 'Worker that holds the kept connection of a broker check. Only that worker may claim the job until scheduled_at + lease margin. NULL for every other job.';
create index if not exists check_jobs_sticky_worker_idx
  on check_jobs (sticky_worker_uid) where sticky_worker_uid is not null;
