-- v0.62.0 — sqlite rollback (parity only; downs are never run in production).

-- SECTION: agent-minimum-version
alter table workers drop column outdated_since;
alter table workers drop column outdated_event_min_version;
