-- v0.68.0 — sqlite rollback (parity only; downs are never run in production).

-- SECTION: agent-idle-window
alter table workers drop column max_idle_seconds;
alter table agents drop column max_idle_seconds;
