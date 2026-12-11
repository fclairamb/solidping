-- v0.68.0 — sqlite rollback (parity only; downs are never run in production).

-- SECTION: agent-parameters
alter table workers drop column parameters;
alter table agents drop column parameters;

-- SECTION: status-page-refresh-interval
alter table status_pages drop column refresh_interval_seconds;
