-- v0.69.0 — sqlite migration.
--
--   SECTION: status-page-refresh-interval   status_pages.refresh_interval_seconds (spec 2026-12-12-01)

-- ==========================================================================
-- SECTION: status-page-refresh-interval
-- ==========================================================================
alter table status_pages add column refresh_interval_seconds integer not null default 30; -- public refresh interval, 0 = off
