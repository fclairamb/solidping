-- v0.67.0 — postgres migration.
--
--   SECTION: agent-system-info   workers.agent_os / agent_arch / agent_kernel / agent_os_name / agent_cpus / agent_go_version (spec 2026-12-09-01)

-- ==========================================================================
-- SECTION: agent-system-info
-- ==========================================================================
alter table workers add column if not exists agent_os text;
alter table workers add column if not exists agent_arch text;
alter table workers add column if not exists agent_kernel text;
alter table workers add column if not exists agent_os_name text;
alter table workers add column if not exists agent_cpus integer;
alter table workers add column if not exists agent_go_version text;
comment on column workers.agent_os is 'GOOS of the agent. NULL = not reported.';
comment on column workers.agent_arch is 'GOARCH of the agent. NULL = not reported.';
comment on column workers.agent_kernel is 'Kernel release (uname -r) the agent runs on. NULL = unknown.';
comment on column workers.agent_os_name is 'Distribution PRETTY_NAME seen by the agent (the image''s inside a container). NULL = unknown.';
comment on column workers.agent_cpus is 'CPU count seen by the agent. NULL = unknown.';
comment on column workers.agent_go_version is 'Go version the agent was built with. NULL = unknown.';
