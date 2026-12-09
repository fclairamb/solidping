-- v0.67.0 — sqlite rollback (parity only; downs are never run in production).

-- SECTION: agent-system-info
alter table workers drop column agent_os;
alter table workers drop column agent_arch;
alter table workers drop column agent_kernel;
alter table workers drop column agent_os_name;
alter table workers drop column agent_cpus;
alter table workers drop column agent_go_version;
