-- v0.62.0 — postgres rollback (parity only; downs are never run in production).

-- SECTION: agent-minimum-version
alter table workers drop column if exists outdated_since;
alter table workers drop column if exists outdated_event_min_version;
