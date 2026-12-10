-- v0.68.0 — postgres rollback (parity only; downs are never run in production).

-- SECTION: agent-idle-window
alter table workers drop column if exists max_idle_seconds;
alter table agents drop column if exists max_idle_seconds;
