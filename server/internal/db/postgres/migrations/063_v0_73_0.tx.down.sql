-- v0.73.0 — Postgres rollback (parity only; downs are never run in production).

-- SECTION: jwt-key-ring
drop index if exists jwt_signing_keys_active_idx;

--bun:split

drop table if exists jwt_signing_keys;

--bun:split

-- SECTION: knowledge-agents
-- LOSSY: the events of AI agents are removed with their actor type.
delete from events where actor_type = 'agent';

--bun:split

alter table events drop constraint if exists events_actor_type_check;

--bun:split

alter table events add constraint events_actor_type_check
  check (actor_type in ('system', 'user', 'api_token', 'service'));

--bun:split

drop index if exists users_agent_integration_uid_idx;

--bun:split

alter table users drop column if exists agent_integration_uid;

--bun:split

-- SECTION: knowledge
drop table if exists knowledge_entry_versions;

--bun:split

drop table if exists knowledge_entries;

--bun:split

-- SECTION: results-maintenance
alter table results alter column organization_uid set statistics -1;

--bun:split

alter table results alter column period_start set statistics -1;

--bun:split

alter table results reset (
    autovacuum_analyze_scale_factor,
    autovacuum_analyze_threshold,
    autovacuum_vacuum_insert_scale_factor,
    autovacuum_vacuum_insert_threshold,
    autovacuum_vacuum_scale_factor
);

--bun:split

-- SECTION: totp-at-rest
comment on column users.totp_secret is 'Base32-encoded TOTP secret for 2FA. NULL if 2FA not configured.';

--bun:split

comment on column users.totp_recovery_codes is 'JSON array of hashed one-time recovery codes for 2FA bypass.';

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

drop index if exists idx_discovered_checks_promoted;
drop index if exists idx_discovered_checks_identity_scan;
drop index if exists idx_discovered_checks_identity_check;

--bun:split

-- The rows found by a check have no job_uid: they cannot survive the rollback.
-- The checks promoted from them stay.
delete from discovered_checks where source_check_uid is not null;

--bun:split

-- The former model has no dismissed state: a dismissed row was soft-deleted.
update discovered_checks set deleted_at = now(), updated_at = now()
 where deleted_at is null and dismissed_at is not null;

--bun:split

-- The former identity is the slug, among the unpromoted rows: keep the newest.
update discovered_checks
   set deleted_at = now(), updated_at = now()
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

alter table discovered_checks drop column if exists reconcile_error;
alter table discovered_checks drop column if exists applied;
alter table discovered_checks drop column if exists dismissed_at;
alter table discovered_checks drop column if exists gone_at;
alter table discovered_checks drop column if exists missed_listings;
alter table discovered_checks drop column if exists missing_since;
alter table discovered_checks drop column if exists last_seen_at;
alter table discovered_checks drop column if exists relation;
alter table discovered_checks drop column if exists item_key;
alter table discovered_checks drop column if exists source_check_uid;
alter table discovered_checks alter column job_uid set not null;

--bun:split

create unique index idx_discovered_checks_identity_active
  on discovered_checks (organization_uid, source, group_key, slug, region)
  where deleted_at is null and promoted_to_check_uid is null;

-- SECTION: scans-removed
-- Nothing to undo: the jobs and tasks it ended stay ended.
