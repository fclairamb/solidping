-- v0.66.0 — postgres rollback (parity only; downs are never run in production).

-- SECTION: incident-targets
drop table if exists incident_targets;
