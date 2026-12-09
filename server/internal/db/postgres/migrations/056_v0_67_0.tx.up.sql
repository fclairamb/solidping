-- v0.67.0 — postgres migration.
--
--   SECTION: agent-system-info   workers.agent_system (spec 2026-12-09-01)

-- ==========================================================================
-- SECTION: agent-system-info
-- ==========================================================================
alter table workers add column if not exists agent_system jsonb;
comment on column workers.agent_system is 'Host the agent runs on: {os, arch, kernel, osName, cpus}. NULL = never reported.';
