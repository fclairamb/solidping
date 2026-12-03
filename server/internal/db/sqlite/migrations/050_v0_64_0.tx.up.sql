-- v0.64.0 — sqlite migration.
--
--   SECTION: section-settings   status_page_sections.settings, typed display knobs of a section; first key `columns` (spec 2026-12-03-04, issue #1220)

-- ==========================================================================
-- SECTION: section-settings (spec 2026-12-03-04, issue #1220)
-- ==========================================================================
-- Additive, with a default, so the previous release's inserts keep working
-- during a rolling deploy. Existing sections get '{}' (one column).
-- settings: JSON object of display settings read while rendering the public page. Keys: columns (1..3, absent = 1).
alter table status_page_sections add column settings text not null default '{}';
