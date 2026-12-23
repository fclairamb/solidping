-- v0.78.0 — SQLite rollback (parity only; downs are never run in production).

-- SECTION: agent-devices
alter table agents drop column device;
