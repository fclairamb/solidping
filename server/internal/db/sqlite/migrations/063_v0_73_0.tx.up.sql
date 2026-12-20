-- v0.73.0 — SQLite migration.
--
-- Frozen once tagged, like every migration: a later change goes in 064.
--
--   SECTION: discovery-from-checks   discovered_checks identity and lifecycle, check_discovery_states, worker_tasks listing index
--   SECTION: scans-removed            jobs of the six scan types, worker_tasks of kind discovery
--   SECTION: knowledge               knowledge_entries, knowledge_entry_versions
--   SECTION: knowledge-agents        knowledge_entries.trigger, users.agent_integration_uid, events actor_type agent
--   SECTION: jwt-key-ring            jwt_signing_keys

-- ==========================================================================
-- SECTION: discovery-from-checks
-- ==========================================================================
-- A check with discovery on lists what its target holds, and the server turns
-- each listed thing into rows of discovered_checks. Rows found by a scan and
-- rows found by a check now share one identity (item_key) and one lifecycle
-- (seen, missing, gone, dismissed): the scans are due to move onto the same
-- mechanism, so nothing here keeps their former rules.
--
-- job_uid becomes nullable and SQLite cannot drop NOT NULL, so the table is
-- rebuilt. No table references discovered_checks, so the rebuild needs no
-- PRAGMA foreign_keys=OFF and can stay in a transaction.
drop table if exists discovered_checks_new;

--bun:split

-- discovered_checks: one suggested check, found by a scan or by a check
create table discovered_checks_new (
  uid                   text primary key,
  organization_uid      text not null references organizations(uid),
  job_uid               text, -- last scan that wrote the row; NULL when a check found it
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
  region                text not null default '', -- region that found the row; '' = the server itself, '@slug' = a private region
  source_check_uid      text references checks(uid) on delete cascade, -- check that listed the thing; NULL for a row found by a scan
  item_key              text not null, -- stable key of the suggested check inside its group (container, port:8080/tcp); the identity of the row with its group
  relation              text, -- relation to the source check that promotion applies: through, depends, autonomous; NULL for a row found by a scan
  last_seen_at          text, -- last listing or scan that held the thing
  missing_since         text, -- first complete listing that did not hold the thing; NULL while it is listed
  missed_listings       integer not null default 0, -- complete listings in a row that did not hold the thing; back to 0 when it is listed again
  gone_at               text, -- set on a promoted row when missed_listings reaches the number its source asks for (discovery.goneAfter); NULL while it is listed
  dismissed_at          text, -- when an admin dismissed the suggestion (the row stays); NULL when not dismissed
  applied               text, -- JSON: owned values discovery last wrote on the promoted check; NULL until promoted
  reconcile_error       text -- why the last update of the promoted check was refused; NULL when none
);

--bun:split

-- Existing rows: the slug was their identity inside the group, so it becomes
-- their item_key, and the last scan that wrote them is when they were last seen.
insert into discovered_checks_new (
  uid, organization_uid, job_uid, source, group_key, group_label, name, slug, type,
  config, metadata, promoted_to_check_uid, discovered_at, created_at, updated_at, deleted_at, region,
  item_key, last_seen_at
)
select
  uid, organization_uid, job_uid, source, group_key, group_label, name, slug, type,
  config, metadata, promoted_to_check_uid, discovered_at, created_at, updated_at, deleted_at, region,
  slug, discovered_at
from discovered_checks;

--bun:split

drop table discovered_checks;

--bun:split

alter table discovered_checks_new rename to discovered_checks;

--bun:split

-- A promoted row now stands for its thing and stops a second suggestion. A row
-- whose promoted check was deleted since must not hide the thing for ever.
update discovered_checks
   set deleted_at = datetime('now'), updated_at = datetime('now')
 where deleted_at is null
   and promoted_to_check_uid is not null
   and exists (select 1 from checks c where c.uid = discovered_checks.promoted_to_check_uid and c.deleted_at is not null);

--bun:split

-- One live row per thing: the promoted row stays, then the newest one.
update discovered_checks
   set deleted_at = datetime('now'), updated_at = datetime('now')
 where uid in (
   select uid from (
     select uid, row_number() over (
       partition by organization_uid, source, region, group_key, item_key
       order by (promoted_to_check_uid is not null) desc, updated_at desc, uid
     ) as rn
     from discovered_checks
     where deleted_at is null
   ) ranked
   where rn > 1
 );

--bun:split

-- The indexes went with the old table.
create index idx_discovered_checks_job        on discovered_checks (job_uid)                  where deleted_at is null;
create index idx_discovered_checks_org_source on discovered_checks (organization_uid, source) where deleted_at is null;

--bun:split

-- One row per thing, whatever its state. Found by a check, it belongs to that check.
create unique index idx_discovered_checks_identity_check
  on discovered_checks (source_check_uid, region, group_key, item_key)
  where source_check_uid is not null and deleted_at is null;

--bun:split

-- Found by a scan, it belongs to the organization, the source and the region.
create unique index idx_discovered_checks_identity_scan
  on discovered_checks (organization_uid, source, region, group_key, item_key)
  where source_check_uid is null and deleted_at is null;

--bun:split

create index idx_discovered_checks_promoted
  on discovered_checks (promoted_to_check_uid)
  where promoted_to_check_uid is not null and deleted_at is null;

--bun:split

-- check_discovery_states: listing state of a check with discovery on, per region.
-- Its own table and not columns of check_jobs: a check_jobs row is rewritten at
-- every claim and every release, and this state changes once per discovery
-- period. A row exists while discovery is on for the check. The listing itself
-- is a worker_tasks row of the check, created when this row says one is due.
create table if not exists check_discovery_states (
  uid               text primary key,
  organization_uid  text not null references organizations(uid) on delete cascade, -- owner organization
  check_uid         text not null references checks(uid) on delete cascade, -- the check that lists
  region            text not null default '', -- region the listing runs from; '' = the server itself, '@slug' = a private region
  last_started_at   text, -- when the last listing task was created; the next one is due one discovery period later; NULL when never listed
  last_succeeded_at text, -- last listing the server recorded; NULL when none yet
  error             text, -- why the last attempt recorded nothing or only a part; NULL when it went well
  item_count        integer, -- number of things in the last recorded listing; NULL when none yet
  complete          integer, -- 0 when the last recorded listing was partial; NULL when none yet
  listing_hash      text, -- hash of the last recorded listing; NULL when none yet
  created_at        text not null default current_timestamp,
  updated_at        text not null default current_timestamp
);

--bun:split

create unique index if not exists check_discovery_states_check_region_idx
  on check_discovery_states (check_uid, region);

--bun:split

create index if not exists check_discovery_states_org_idx
  on check_discovery_states (organization_uid);

--bun:split

-- A check has one active task at most (worker_tasks_check_active_idx). A
-- listing is per region, and it must not block, or be blocked by, another
-- task of the same check: the listings get their own rule.
drop index if exists worker_tasks_check_active_idx;

--bun:split

create unique index if not exists worker_tasks_check_active_idx
  on worker_tasks (check_uid) where status in ('pending', 'claimed') and kind <> 'check_discovery';

--bun:split

create unique index if not exists worker_tasks_check_discovery_active_idx
  on worker_tasks (check_uid, region) where status in ('pending', 'claimed') and kind = 'check_discovery';

--bun:split

-- ==========================================================================
-- SECTION: scans-removed
-- ==========================================================================
-- The discovery scans are removed (spec 2026-12-19-05): listing checks
-- replace them. A queued scan job of a type the server no longer knows would
-- be claimed and released forever, and a LAN chunk of kind discovery would
-- wait for an executor no agent runs: both are ended here, with a reason that
-- names this version. The rows past scans found (discovered_checks) stay.
update jobs
   set status = 'failed',
       output = json_object('error', 'discovery scans were removed in v0.73.0: list with a check instead (lan-scan, docker, kubernetes, freebox_line)'),
       updated_at = current_timestamp
 where type in ('network_discovery', 'network_discovery_plan', 'network_discovery_agent_plan',
                'freebox_lan_discovery', 'container_discovery', 'kubernetes_discovery')
   and status in ('pending', 'running');

--bun:split

update worker_tasks
   set status = 'cancelled',
       error_code = 'scans_removed_v0_73_0',
       lease_until = null,
       updated_at = current_timestamp
 where kind = 'discovery'
   and status in ('pending', 'claimed');

--bun:split

-- ==========================================================================
-- SECTION: knowledge
-- ==========================================================================

-- knowledge_entries: what the operators of an organization wrote about it, a
-- check group or a check (one context per scope, short notes), read by people
-- on call and by AI agents (spec 2026-12-11-11).
create table if not exists knowledge_entries (
  uid               text primary key,
  organization_uid  text not null references organizations(uid) on delete cascade, -- owner organization
  check_group_uid   text references check_groups(uid) on delete cascade, -- group the entry is about; NULL for the org or a check
  check_uid         text references checks(uid) on delete cascade, -- check the entry is about; NULL for the org or a group
  kind              text not null, -- context (one per scope) or note; checked in Go
  title             text, -- title of a note; NULL for a context
  body              text not null default '', -- Markdown text
  fields            text, -- JSON fields of a context (owner, access, logs, criticality); NULL for a note
  status            text not null default 'active', -- active or archived
  author_type       text not null default 'user', -- who wrote the current version: user
  author_uid        text references users(uid) on delete set null, -- user who wrote the current version
  validated_at      text, -- when a human validated the entry; NULL when not validated (unused for now)
  validated_by      text references users(uid) on delete set null, -- user who validated the entry
  version           integer not null default 1, -- current version number
  created_at        text not null default (datetime('now')),
  updated_at        text not null default (datetime('now')),
  deleted_at        text,
  check (check_group_uid is null or check_uid is null)
);

--bun:split

create unique index if not exists knowledge_entries_context_scope_idx
  on knowledge_entries (organization_uid, coalesce(check_group_uid, ''), coalesce(check_uid, ''))
  where kind = 'context' and deleted_at is null;

--bun:split

create index if not exists idx_knowledge_entries_check_group
  on knowledge_entries (check_group_uid) where deleted_at is null;

--bun:split

create index if not exists idx_knowledge_entries_check
  on knowledge_entries (check_uid) where deleted_at is null;

--bun:split

create index if not exists idx_knowledge_entries_org_kind
  on knowledge_entries (organization_uid, kind) where deleted_at is null;

--bun:split

-- knowledge_entry_versions: previous states of a knowledge entry, one row per
-- replaced version; the 50 latest are kept per entry.
create table if not exists knowledge_entry_versions (
  entry_uid    text not null references knowledge_entries(uid) on delete cascade, -- the knowledge entry
  version      integer not null, -- version number of this state
  title        text, -- title at that version; NULL for a context
  body         text not null default '', -- Markdown text at that version
  fields       text, -- JSON context fields at that version; NULL for a note
  author_type  text not null default 'user', -- who wrote that version: user
  author_uid   text references users(uid) on delete set null, -- user who wrote that version
  created_at   text not null default (datetime('now')),
  primary key (entry_uid, version)
);

--bun:split

-- ==========================================================================
-- SECTION: knowledge-agents
-- ==========================================================================

-- Runbooks (spec 2026-12-11-12): when a runbook applies, as JSON (checkTypes,
-- failureReasonContains, labels, on). NULL or empty means always.
alter table knowledge_entries add column "trigger" text;

--bun:split

-- The service-account user of an AI agent (A2A) integration: no password,
-- refused at every login path, hidden from the members list. NULL for a person.
alter table users add column agent_integration_uid text references integrations(uid) on delete cascade;

--bun:split

create unique index if not exists users_agent_integration_uid_idx
  on users (agent_integration_uid) where agent_integration_uid is not null;

--bun:split

-- Events written by an AI agent's credential carry actor_type agent. SQLite
-- cannot alter a CHECK constraint, so events is rebuilt (as in 015). No table
-- references events, so the rebuild stays in the transaction.
drop table if exists events_new;

--bun:split

create table events_new (
  uid               text primary key,
  organization_uid  text not null references organizations(uid) on delete cascade, -- Owning organization
  incident_uid      text references incidents(uid) on delete cascade, -- Related incident. NULL for non-incident events
  check_uid         text references checks(uid) on delete cascade, -- Related check. NULL for non-check events
  job_uid           text, -- Related background job (e.g., notification delivery)
  event_type        text not null, -- Event type: check.created, auth.login_failed, member.role_changed, etc.
  -- Who triggered the event. 'api_token' = a personal access token; 'service'
  -- = a signed service-to-service call; 'agent' = an AI agent's credential.
  actor_type        text not null check (actor_type in ('system', 'user', 'api_token', 'service', 'agent')),
  actor_uid         text references users(uid), -- Acting user (the spec's "actor_user_uid"). NULL for system events
  payload           text, -- Event-specific data as JSON
  created_at        text not null default (datetime('now')),
  source_ip         text, -- Client address. NULL when unknown or audit.capture_ip is off
  user_agent        text  -- Raw User-Agent header, truncated. NULL when absent
);

--bun:split

insert into events_new (
  uid, organization_uid, incident_uid, check_uid, job_uid,
  event_type, actor_type, actor_uid, payload, created_at, source_ip, user_agent
)
select
  uid, organization_uid, incident_uid, check_uid, job_uid,
  event_type, actor_type, actor_uid, payload, created_at, source_ip, user_agent
from events;

--bun:split

drop table events;

--bun:split

alter table events_new rename to events;

--bun:split

create index if not exists idx_events_org_created on events (organization_uid, created_at desc);

--bun:split

create index if not exists idx_events_org_incident_created on events (organization_uid, incident_uid, created_at) where incident_uid is not null;

--bun:split

create index if not exists idx_events_check_created on events (check_uid, created_at desc) where check_uid is not null;

--bun:split

create index if not exists idx_events_type_created on events (event_type, created_at desc);

--bun:split

create index if not exists idx_events_actor on events (actor_uid, created_at desc) where actor_uid is not null;

--bun:split

create index if not exists idx_events_org_type_created
  on events (organization_uid, event_type, created_at desc);

--bun:split

create index if not exists idx_events_created on events (created_at);

--bun:split

-- ==========================================================================
-- SECTION: jwt-key-ring
-- ==========================================================================
-- The keys that sign sessions and the links that leave the server in mails and
-- messages (spec 2026-12-20-02). Two rings share the table, told apart by type:
--   session  bearer and purpose tokens; everything it signs expires within
--            about an hour, so a retired session key goes soon after
--   link     ack and unsubscribe links, Mattermost actions, signed file URLs;
--            they live up to a year, and so does a retired link key
-- secret is sealed with the system data key when a master key is configured.
-- Exactly one key per type is active (retired_at is null): the unique index
-- lets instances started together on an empty database converge on one key.
create table if not exists jwt_signing_keys (
  kid           text         primary key,
  type          text         not null,
  secret        text         not null,
  created_at    text         not null default (datetime('now')),
  retired_at    text,
  verify_until  text,
  source        text
);

--bun:split

create unique index if not exists jwt_signing_keys_active_idx
  on jwt_signing_keys (type) where retired_at is null;
