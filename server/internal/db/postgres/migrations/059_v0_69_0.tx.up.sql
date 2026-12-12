-- v0.69.0 — postgres migration.
--
--   SECTION: status-page-refresh-interval   status_pages.refresh_interval_seconds (spec 2026-12-12-01)

-- ==========================================================================
-- SECTION: status-page-refresh-interval
-- ==========================================================================
alter table status_pages add column if not exists refresh_interval_seconds integer not null default 30;
comment on column status_pages.refresh_interval_seconds is 'How often the public page refreshes itself, in seconds. 0 = off. Allowed: 0, 15, 30, 60, 300.';
