-- v0.69.0 — postgres rollback.

-- SECTION: status-page-refresh-interval
alter table status_pages drop column if exists refresh_interval_seconds;
