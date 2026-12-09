-- v0.67.0 — sqlite migration.
--
--   SECTION: agent-system-info   workers.agent_system (spec 2026-12-09-01)

-- ==========================================================================
-- SECTION: agent-system-info
-- ==========================================================================
alter table workers add column agent_system text; -- JSON {os, arch, kernel, osName, cpus}. NULL = never reported
