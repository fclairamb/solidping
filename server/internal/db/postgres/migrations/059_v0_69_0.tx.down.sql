-- v0.69.0 — postgres rollback.

-- SECTION: status-page-refresh-interval
alter table status_pages drop column if exists refresh_interval_seconds;

-- SECTION: check-jobs-sticky-worker
drop index if exists check_jobs_sticky_worker_idx;
alter table check_jobs drop column if exists sticky_worker_uid;
