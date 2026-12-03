-- v0.63.0 — postgres rollback (parity only; downs are never run in production).

-- SECTION: check-deleted-incident-race
-- Data-only backfill: nothing to undo (reopening the orphans would bring the bug back).
select 1;

-- SECTION: publication-component-impacts
drop table if exists incident_publication_impacts;

-- SECTION: section-collapsed-by-default
alter table status_page_sections drop column collapsed_by_default;
