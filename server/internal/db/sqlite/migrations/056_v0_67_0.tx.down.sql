-- v0.67.0 — sqlite rollback (parity only; downs are never run in production).

-- SECTION: agent-system-info
alter table workers drop column agent_system;
