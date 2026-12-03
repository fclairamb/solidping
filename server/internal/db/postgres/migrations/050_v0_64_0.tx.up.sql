-- v0.64.0 — postgres migration.
--
--   SECTION: section-settings   status_page_sections.settings, per-section display knobs (columns) (spec 2026-12-03-04, issue #1220)

-- ==========================================================================
-- SECTION: section-settings (spec 2026-12-03-04, issue #1220)
-- ==========================================================================
-- Typed JSON of display knobs read only while rendering (columns). The default
-- keeps the previous release's inserts working during a rolling deploy.
alter table status_page_sections add column if not exists settings jsonb not null default '{}'::jsonb;
