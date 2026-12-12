-- v0.69.0 — sqlite rollback.

-- SECTION: status-page-refresh-interval
alter table status_pages drop column refresh_interval_seconds;
