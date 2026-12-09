-- v0.67.0 — sqlite migration.
--
--   SECTION: agent-system-info   workers.agent_os / agent_arch / agent_kernel / agent_os_name / agent_cpus / agent_go_version (spec 2026-12-09-01)

-- ==========================================================================
-- SECTION: agent-system-info
-- ==========================================================================
alter table workers add column agent_os text; -- GOOS of the agent. NULL = not reported
alter table workers add column agent_arch text; -- GOARCH of the agent
alter table workers add column agent_kernel text; -- Kernel release (uname -r)
alter table workers add column agent_os_name text; -- Distribution PRETTY_NAME seen by the agent
alter table workers add column agent_cpus integer; -- CPU count seen by the agent
alter table workers add column agent_go_version text; -- Go version the agent was built with
