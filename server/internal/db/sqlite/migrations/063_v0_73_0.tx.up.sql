-- v0.73.0 — SQLite migration.
--
-- Frozen once tagged, like every migration: a later change goes in 064.
--
--   SECTION: discovery-from-checks   discovered_checks identity and lifecycle, check_discovery_states, worker_tasks listing index
--   SECTION: scans-removed            jobs of the six scan types, worker_tasks of kind discovery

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
