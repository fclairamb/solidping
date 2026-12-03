-- v0.64.0 — postgres migration.
--
--   SECTION: section-settings   status_page_sections.settings, typed display knobs of a section; first key `columns` (spec 2026-12-03-04, issue #1220)

-- ==========================================================================
-- SECTION: section-settings (spec 2026-12-03-04, issue #1220)
-- ==========================================================================
-- Additive, with a default, so the previous release's inserts keep working
-- during a rolling deploy. Existing sections get '{}' (one column).
alter table status_page_sections add column if not exists settings jsonb not null default '{}'::jsonb;
comment on column status_page_sections.settings is 'Display settings read while rendering the public page (JSON object). Keys: columns (1..3, absent = 1).';
