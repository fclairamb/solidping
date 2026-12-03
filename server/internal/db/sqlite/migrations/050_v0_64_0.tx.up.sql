-- v0.64.0 — sqlite twin of the Postgres 050_v0_64_0 migration.
--
--   SECTION: section-settings   status_page_sections.settings, per-section display knobs (columns) (spec 2026-12-03-04, issue #1220)

-- ==========================================================================
-- SECTION: section-settings (spec 2026-12-03-04, issue #1220)
-- ==========================================================================
alter table status_page_sections add column settings text not null default '{}';
