-- v0.67.0 — postgres rollback (parity only; downs are never run in production).

-- SECTION: agent-system-info
alter table workers drop column if exists agent_system;
