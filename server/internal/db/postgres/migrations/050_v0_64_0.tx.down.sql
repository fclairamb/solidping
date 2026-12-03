-- v0.64.0 — postgres rollback (parity only; downs are never run in production).

-- SECTION: section-settings
alter table status_page_sections drop column settings;
