-- v0.68.0 — postgres rollback (parity only; downs are never run in production).

-- SECTION: agent-parameters
alter table workers drop column if exists parameters;
alter table agents drop column if exists parameters;

-- SECTION: status-page-refresh-interval
alter table status_pages drop column if exists refresh_interval_seconds;
