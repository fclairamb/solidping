-- v0.73.0 — SQLite rollback (parity only; downs are never run in production).

-- SECTION: jwt-key-ring
drop index if exists jwt_signing_keys_active_idx;

--bun:split

drop table if exists jwt_signing_keys;

--bun:split

-- SECTION: knowledge-agents
-- The agent_integration_uid column and the wider
-- events.actor_type check stay (SQLite cannot drop a referencing column or
-- alter a CHECK without a rebuild, and both are harmless to the former server).
drop index if exists users_agent_integration_uid_idx;

--bun:split

-- SECTION: knowledge
drop table if exists knowledge_entry_versions;

--bun:split

drop table if exists knowledge_entries;

--bun:split

-- SECTION: discovery-from-checks
-- The listing tasks belong to a kind the former server does not know, and the
-- former index allows one active task per check.
delete from worker_tasks where kind = 'check_discovery';

--bun:split

drop index if exists worker_tasks_check_discovery_active_idx;
drop index if exists worker_tasks_check_active_idx;

--bun:split

create unique index if not exists worker_tasks_check_active_idx
  on worker_tasks (check_uid) where status in ('pending', 'claimed');

--bun:split

drop table if exists check_discovery_states;

--bun:split

-- Same rebuild as the up migration, back to job_uid NOT NULL. The rows found
-- by a check have no job_uid and are not copied; the checks promoted from them
-- stay. The former model has no dismissed state: a dismissed row is copied as
-- a soft-deleted one.
drop table if exists discovered_checks_old;

--bun:split

create table discovered_checks_old (
  uid                   text primary key,
  organization_uid      text not null references organizations(uid),
  job_uid               text not null,
  source                text not null,
  group_key             text not null,
  group_label           text not null,
  name                  text not null,
  slug                  text not null,
  type                  text not null,
  config                text not null default '{}',
  metadata              text,
  promoted_to_check_uid text references checks(uid),
  discovered_at         text not null default (datetime('now')),
  created_at            text not null default (datetime('now')),
  updated_at            text not null default (datetime('now')),
  deleted_at            text,
  region                text not null default ''
);

--bun:split

insert into discovered_checks_old (
  uid, organization_uid, job_uid, source, group_key, group_label, name, slug, type,
  config, metadata, promoted_to_check_uid, discovered_at, created_at, updated_at, deleted_at, region
)
select
  uid, organization_uid, job_uid, source, group_key, group_label, name, slug, type,
  config, metadata, promoted_to_check_uid, discovered_at, created_at, updated_at,
  case when dismissed_at is not null and deleted_at is null then datetime('now') else deleted_at end,
  region
from discovered_checks
where source_check_uid is null;

--bun:split

drop table discovered_checks;

--bun:split

alter table discovered_checks_old rename to discovered_checks;

--bun:split

-- The former identity is the slug, among the unpromoted rows: keep the newest.
update discovered_checks
   set deleted_at = datetime('now'), updated_at = datetime('now')
 where uid in (
   select uid from (
     select uid, row_number() over (
       partition by organization_uid, source, group_key, slug, region
       order by updated_at desc, uid
     ) as rn
     from discovered_checks
     where deleted_at is null and promoted_to_check_uid is null
   ) ranked
   where rn > 1
 );

--bun:split

create index idx_discovered_checks_job        on discovered_checks (job_uid)                  where deleted_at is null;
create index idx_discovered_checks_org_source on discovered_checks (organization_uid, source) where deleted_at is null;

--bun:split

create unique index idx_discovered_checks_identity_active
  on discovered_checks (organization_uid, source, group_key, slug, region)
  where deleted_at is null and promoted_to_check_uid is null;

-- SECTION: scans-removed
-- Nothing to undo: the jobs and tasks it ended stay ended.
