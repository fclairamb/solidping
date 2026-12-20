-- v0.73.0 — Postgres migration.
--
-- Frozen once tagged, like every migration: a later change goes in 064.
--
--   SECTION: discovery-from-checks   discovered_checks identity and lifecycle, check_discovery_states, worker_tasks listing index
--   SECTION: scans-removed            jobs of the six scan types, worker_tasks of kind discovery
--   SECTION: totp-at-rest            users.totp_secret   users.totp_recovery_codes
--   SECTION: results-maintenance     results autovacuum/autoanalyze thresholds, statistics targets (fclairamb/solidping-business#193)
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
alter table discovered_checks alter column job_uid drop not null;

--bun:split

alter table discovered_checks add column if not exists source_check_uid uuid references checks(uid) on delete cascade;
alter table discovered_checks add column if not exists item_key         text;
alter table discovered_checks add column if not exists relation         text;
alter table discovered_checks add column if not exists last_seen_at     timestamptz;
alter table discovered_checks add column if not exists missing_since    timestamptz;
alter table discovered_checks add column if not exists missed_listings  integer not null default 0;
alter table discovered_checks add column if not exists gone_at          timestamptz;
alter table discovered_checks add column if not exists dismissed_at     timestamptz;
alter table discovered_checks add column if not exists applied          jsonb;
alter table discovered_checks add column if not exists reconcile_error  text;

--bun:split

-- Existing rows: the slug was their identity inside the group, so it becomes
-- their item_key, and the last scan that wrote them is when they were last seen.
update discovered_checks set item_key = slug, last_seen_at = discovered_at where item_key is null;

--bun:split

alter table discovered_checks alter column item_key set not null;

--bun:split

-- A promoted row now stands for its thing and stops a second suggestion. A row
-- whose promoted check was deleted since must not hide the thing for ever: it
-- goes, as a rescan would suggest the thing again today.
update discovered_checks d
   set deleted_at = now(), updated_at = now()
 where d.deleted_at is null
   and d.promoted_to_check_uid is not null
   and exists (select 1 from checks c where c.uid = d.promoted_to_check_uid and c.deleted_at is not null);

--bun:split

-- One live row per thing. Until now a thing could have a promoted row and a
-- new suggestion side by side: the promoted row stays, then the newest one.
update discovered_checks
   set deleted_at = now(), updated_at = now()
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

-- The former identity covered the unpromoted rows only and used the slug.
drop index if exists idx_discovered_checks_identity_active;

--bun:split

-- One row per thing, whatever its state (new, promoted, dismissed, gone): a
-- listing or a scan upserts on its index, so a dismissed or promoted thing is
-- never suggested twice. Found by a check, the thing belongs to that check.
create unique index if not exists idx_discovered_checks_identity_check
  on discovered_checks (source_check_uid, region, group_key, item_key)
  where source_check_uid is not null and deleted_at is null;

--bun:split

-- Found by a scan, it belongs to the organization, the source and the region.
create unique index if not exists idx_discovered_checks_identity_scan
  on discovered_checks (organization_uid, source, region, group_key, item_key)
  where source_check_uid is null and deleted_at is null;

--bun:split

-- "Found by" and "Gone from source" on a check: the row that promoted it.
create index if not exists idx_discovered_checks_promoted
  on discovered_checks (promoted_to_check_uid)
  where promoted_to_check_uid is not null and deleted_at is null;

--bun:split

comment on column discovered_checks.job_uid is 'Last scan that wrote the row. NULL when a check found it.';
comment on column discovered_checks.source_check_uid is 'Check that listed the thing. NULL for a row found by a scan.';
comment on column discovered_checks.item_key is 'Stable key of the suggested check inside its group, given by the suggester (container, port:8080/tcp). The identity of the row with its group, whatever its state.';
comment on column discovered_checks.relation is 'Relation to the source check that promotion applies: through, depends or autonomous. NULL for a row found by a scan.';
comment on column discovered_checks.last_seen_at is 'Last listing or scan that held the thing.';
comment on column discovered_checks.missing_since is 'First complete listing that did not hold the thing. NULL while it is listed.';
comment on column discovered_checks.missed_listings is 'Complete listings in a row that did not hold the thing. Back to 0 when it is listed again.';
comment on column discovered_checks.gone_at is 'Set on a promoted row when missed_listings reaches the number its source asks for (discovery.goneAfter, Gone from source). NULL while it is listed.';
comment on column discovered_checks.dismissed_at is 'When an admin dismissed the suggestion. The row stays, so that the next listing or scan does not suggest it again. NULL when not dismissed.';
comment on column discovered_checks.applied is 'Owned values discovery last wrote on the promoted check ({"name": ..., "config": {...}}), the base of the three-way comparison. NULL until promoted.';
comment on column discovered_checks.reconcile_error is 'Why the last update of the promoted check was refused. NULL when none.';

--bun:split

-- Listing state of one check in one region. It lives in its own table and not
-- on check_jobs: a check_jobs row is rewritten at every claim and every
-- release, and this state changes once per discovery period. A row exists
-- while discovery is on for the check. The listing itself is a worker_tasks
-- row of the check, created when this row says one is due.
create table if not exists check_discovery_states (
  uid               uuid         primary key default gen_random_uuid(),
  organization_uid  uuid         not null references organizations(uid) on delete cascade,
  check_uid         uuid         not null references checks(uid) on delete cascade,
  region            text         not null default '',
  last_started_at   timestamptz,
  last_succeeded_at timestamptz,
  error             text,
  item_count        integer,
  complete          boolean,
  listing_hash      text,
  created_at        timestamptz  not null default now(),
  updated_at        timestamptz  not null default now()
);

--bun:split

create unique index if not exists check_discovery_states_check_region_idx
  on check_discovery_states (check_uid, region);

--bun:split

create index if not exists check_discovery_states_org_idx
  on check_discovery_states (organization_uid);

--bun:split

comment on table check_discovery_states is 'Listing state of a check with discovery on, per region: when it last listed what its target holds and how that went. Kept out of check_jobs, whose rows are rewritten at every run.';

--bun:split

comment on column check_discovery_states.organization_uid is 'Owner organization.';
comment on column check_discovery_states.check_uid is 'The check that lists.';
comment on column check_discovery_states.region is 'Region the listing runs from, as on discovered_checks: empty for the server itself, @slug for a private region.';
comment on column check_discovery_states.last_started_at is 'When the last listing task was created. The next one is due one discovery period later. NULL when never listed.';
comment on column check_discovery_states.last_succeeded_at is 'Last listing the server recorded. NULL when none yet.';
comment on column check_discovery_states.error is 'Why the last attempt recorded nothing or only a part (no_capable_worker, list_failed, payload_rejected, inventory_full). NULL when it went well.';
comment on column check_discovery_states.item_count is 'Number of things in the last recorded listing. NULL when none yet.';
comment on column check_discovery_states.complete is 'FALSE when the last recorded listing was partial: nothing is flagged gone from it. NULL when none yet.';
comment on column check_discovery_states.listing_hash is 'Hash of the last recorded listing, to skip an identical one. NULL when none yet.';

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
-- SECTION: totp-at-rest
-- ==========================================================================
-- 2FA material storage documentation only: no data changes. At startup the
-- server seals existing plaintext seeds with the system DEK (when a master
-- key is configured) and hashes legacy plaintext recovery codes, in place.

-- With a master key configured the column holds an encrypted envelope (JSON
-- object with the AES-256-GCM-sealed value); without one it keeps the legacy
-- base32 seed.
comment on column users.totp_secret is 'TOTP seed for 2FA: sealed envelope (JSON, encrypted with the system DEK) when a master key is configured, base32 seed otherwise. NULL if 2FA not configured.';

--bun:split

comment on column users.totp_recovery_codes is 'JSON array of password hashes (Argon2id by default) of the one-time 2FA recovery codes; the plaintext codes are shown once at confirmation and never stored.';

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
       output = jsonb_build_object('error', 'discovery scans were removed in v0.73.0: list with a check instead (lan-scan, docker, kubernetes, freebox_line)'),
       updated_at = now()
 where type in ('network_discovery', 'network_discovery_plan', 'network_discovery_agent_plan',
                'freebox_lan_discovery', 'container_discovery', 'kubernetes_discovery')
   and status in ('pending', 'running');

--bun:split

update worker_tasks
   set status = 'cancelled',
       error_code = 'scans_removed_v0_73_0',
       lease_until = null,
       updated_at = now()
 where kind = 'discovery'
   and status in ('pending', 'claimed');

--bun:split

-- ==========================================================================
-- SECTION: results-maintenance
-- ==========================================================================
-- `results` only grows at its recent end, and every hot reader (the results
-- list, the org availability windows) asks for that end. With the global
-- defaults a large table is re-analyzed after 10 % of it changed and its
-- visibility map refreshed after 20 % of it was inserted, i.e. days apart:
--   - no index leads with period_start, so the planner cannot probe the real
--     newest value and estimates a recent window from a histogram that stops
--     at the last ANALYZE (dev: 106k rows estimated, 811k read for 2 days);
--   - rows inserted since the last vacuum are not all-visible, so the
--     index-only scans of the availability tiers fetch them from the heap
--     (87k heap fetches for that window).
-- Small, bounded scale factors keep both a fraction of a day behind instead.
-- An insert-driven vacuum only visits the pages not yet all-visible, so it
-- stays cheap however large the table grows.
alter table results set (
    autovacuum_analyze_scale_factor = 0.005,
    autovacuum_analyze_threshold = 10000,
    autovacuum_vacuum_insert_scale_factor = 0.005,
    autovacuum_vacuum_insert_threshold = 10000,
    autovacuum_vacuum_scale_factor = 0.02
);

--bun:split

-- The org and time columns drive every estimate above: a finer histogram on
-- period_start and a longer most-common-values list on organization_uid (the
-- busiest orgs are the ones that time out). 500 samples 150k rows per
-- ANALYZE, against 30k by default.
alter table results alter column period_start set statistics 500;

--bun:split

alter table results alter column organization_uid set statistics 500;

--bun:split

-- ==========================================================================
-- SECTION: knowledge
-- ==========================================================================

-- What the operators of an organization wrote down about it, a check group or
-- a check: its context (how it is set up, who owns it, where its logs are) and
-- short notes. Read by humans on call and by the AI agents an incident is
-- handed to (spec 2026-12-11-11).
create table if not exists knowledge_entries (
  uid               uuid         primary key default gen_random_uuid(),
  organization_uid  uuid         not null references organizations(uid) on delete cascade,
  check_group_uid   uuid         references check_groups(uid) on delete cascade,
  check_uid         uuid         references checks(uid) on delete cascade,
  kind              text         not null,
  title             text,
  body              text         not null default '',
  fields            jsonb,
  status            text         not null default 'active',
  author_type       text         not null default 'user',
  author_uid        uuid         references users(uid) on delete set null,
  validated_at      timestamptz,
  validated_by      uuid         references users(uid) on delete set null,
  version           integer      not null default 1,
  created_at        timestamptz  not null default now(),
  updated_at        timestamptz  not null default now(),
  deleted_at        timestamptz,
  constraint knowledge_entries_one_scope_chk check (check_group_uid is null or check_uid is null)
);

--bun:split

create unique index if not exists knowledge_entries_context_scope_idx
  on knowledge_entries (organization_uid, coalesce(check_group_uid::text, ''), coalesce(check_uid::text, ''))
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

comment on table knowledge_entries is 'Knowledge the operators of an organization wrote about it, a check group or a check: one context per scope and short notes. Read by people on call and by AI agents.';

--bun:split

comment on column knowledge_entries.organization_uid is 'Owner organization.';
comment on column knowledge_entries.check_group_uid is 'Check group the entry is about. NULL when it is about the organization or a check.';
comment on column knowledge_entries.check_uid is 'Check the entry is about. NULL when it is about the organization or a check group. At most one of check_group_uid and check_uid is set.';
comment on column knowledge_entries.kind is 'context (one per scope) or note. Checked in Go: runbook arrives later.';
comment on column knowledge_entries.title is 'Title of a note. NULL for a context.';
comment on column knowledge_entries.body is 'Markdown text.';
comment on column knowledge_entries.fields is 'Typed fields of a context: owner, access, logs, criticality (low, medium, high, critical). NULL for a note.';
comment on column knowledge_entries.status is 'active or archived.';
comment on column knowledge_entries.author_type is 'Who wrote the current version: user.';
comment on column knowledge_entries.author_uid is 'User who wrote the current version. NULL when that user was deleted.';
comment on column knowledge_entries.validated_at is 'When a human validated the entry. NULL when not validated (unused for now).';
comment on column knowledge_entries.validated_by is 'User who validated the entry. NULL when not validated.';
comment on column knowledge_entries.version is 'Current version number, 1 at creation, plus one at each change of the title, body or fields.';

--bun:split

-- Previous states of a knowledge entry, one row per replaced version. The 50
-- latest are kept per entry.
create table if not exists knowledge_entry_versions (
  entry_uid    uuid         not null references knowledge_entries(uid) on delete cascade,
  version      integer      not null,
  title        text,
  body         text         not null default '',
  fields       jsonb,
  author_type  text         not null default 'user',
  author_uid   uuid         references users(uid) on delete set null,
  created_at   timestamptz  not null default now(),
  primary key (entry_uid, version)
);

--bun:split

comment on table knowledge_entry_versions is 'Previous states of a knowledge entry. Every change writes the state it replaces here; the 50 latest are kept per entry.';

--bun:split

comment on column knowledge_entry_versions.entry_uid is 'The knowledge entry.';
comment on column knowledge_entry_versions.version is 'Version number of this state.';
comment on column knowledge_entry_versions.title is 'Title at that version. NULL for a context.';
comment on column knowledge_entry_versions.body is 'Markdown text at that version.';
comment on column knowledge_entry_versions.fields is 'Context fields at that version. NULL for a note.';
comment on column knowledge_entry_versions.author_type is 'Who wrote that version: user.';
comment on column knowledge_entry_versions.author_uid is 'User who wrote that version. NULL when that user was deleted.';

--bun:split

-- ==========================================================================
-- SECTION: knowledge-agents
-- ==========================================================================

-- Runbooks (spec 2026-12-11-12): when a runbook applies. Every key optional,
-- all given keys must match: checkTypes, failureReasonContains, labels, on.
alter table knowledge_entries add column if not exists "trigger" jsonb;

--bun:split

comment on column knowledge_entries."trigger" is 'When a runbook applies, as JSON: checkTypes, failureReasonContains, labels (key:value), on (incident, degraded, any). NULL or empty means always. NULL for a context or a note.';
comment on column knowledge_entries.kind is 'context (one per scope), note or runbook. Checked in Go.';
comment on column knowledge_entries.author_type is 'Who wrote the current version: user, or agent (the service-account user of an AI agent integration).';
comment on column knowledge_entries.validated_at is 'When a human validated a note an AI agent wrote. NULL when not validated.';
comment on column knowledge_entry_versions.author_type is 'Who wrote that version: user or agent.';

--bun:split

-- An AI agent (A2A) integration acts through a service-account user: no
-- password, refused at every login path, hidden from the members list.
alter table users add column if not exists agent_integration_uid uuid references integrations(uid) on delete cascade;

--bun:split

create unique index if not exists users_agent_integration_uid_idx
  on users (agent_integration_uid) where agent_integration_uid is not null;

--bun:split

comment on column users.agent_integration_uid is 'Set when this user is the service account of an AI agent (A2A) integration: it cannot sign in, holds the viewer role and is hidden from the members list. NULL for a person.';

--bun:split

-- Events written by an AI agent's credential carry actor_type agent.
alter table events drop constraint if exists events_actor_type_check;

--bun:split

alter table events add constraint events_actor_type_check
  check (actor_type in ('system', 'user', 'api_token', 'service', 'agent'));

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
  created_at    timestamptz  not null default now(),
  retired_at    timestamptz,
  verify_until  timestamptz,
  source        text
);

--bun:split

create unique index if not exists jwt_signing_keys_active_idx
  on jwt_signing_keys (type) where retired_at is null;

--bun:split

comment on table jwt_signing_keys is 'Keys that sign session tokens (type session) and the links sent in mails and messages (type link). One active key per type; a retired key verifies until verify_until, then the maintenance job deletes it.';

--bun:split

comment on column jwt_signing_keys.kid is 'Key id carried by every token and link the key signs.';
comment on column jwt_signing_keys.type is 'session (bearer and purpose tokens) or link (ack and unsubscribe links, Mattermost actions, signed file URLs). Each type rotates and expires on its own.';
comment on column jwt_signing_keys.secret is 'Signing secret, sealed with the system data key when a master key is configured.';
comment on column jwt_signing_keys.created_at is 'When the key entered the ring.';
comment on column jwt_signing_keys.retired_at is 'When the key stopped signing. NULL for the active key of its type.';
comment on column jwt_signing_keys.verify_until is 'Past it, the retired key is rejected and deleted. NULL for the active key.';
comment on column jwt_signing_keys.source is 'imported_env for the pre-ring secret (SP_AUTH_JWT_SECRET or the stored auth.jwt_secret), which only verifies. NULL for a key the server generated.';
