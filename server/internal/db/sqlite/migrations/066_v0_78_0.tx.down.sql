-- v0.78.0 — SQLite rollback (parity only; downs are never run in production).

-- SECTION: agent-capabilities
alter table agents drop column capabilities;
