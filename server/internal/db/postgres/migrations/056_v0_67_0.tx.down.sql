-- v0.67.0 — postgres rollback (parity only; downs are never run in production).

-- SECTION: agent-system-info
alter table workers drop column if exists agent_os;
alter table workers drop column if exists agent_arch;
alter table workers drop column if exists agent_kernel;
alter table workers drop column if exists agent_os_name;
alter table workers drop column if exists agent_cpus;
alter table workers drop column if exists agent_go_version;
