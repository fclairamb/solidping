-- v0.64.0 — postgres migration.
--
--   SECTION: section-settings   status_page_sections.settings, typed display knobs of a section; first keys `columns` (spec 2026-12-03-04, issue #1220) and `collapsedByDefault` (spec 2026-12-03-05)

-- ==========================================================================
-- SECTION: section-settings (spec 2026-12-03-04, issue #1220)
-- ==========================================================================
-- Additive, with a default, so the previous release's inserts keep working
-- during a rolling deploy. Existing sections get '{}' (one column).
alter table status_page_sections add column if not exists settings jsonb not null default '{}'::jsonb;
comment on column status_page_sections.settings is 'Display settings read while rendering the public page (JSON object). Keys: columns (1..3, absent = 1), collapsedByDefault (bool, absent = fall back to the legacy collapsed_by_default column).';

-- Move collapsedByDefault into settings (spec 2026-12-03-05): EXPAND step. The
-- legacy collapsed_by_default column stays (the previous release reads and
-- writes it during a rolling deploy); it is dropped in a later release.
update status_page_sections set settings = settings || '{"collapsedByDefault": true}'::jsonb where collapsed_by_default;
