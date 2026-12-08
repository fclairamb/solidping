-- v0.66.0 — sqlite migration.
--
--   SECTION: incident-targets   incident_targets, the checks and check groups a declared incident covers (spec 2026-12-07-01, issue #1272)
--   SECTION: scheduling-review  checks.phase_offset*, workers.pool_size, fast_lane_reserved, max_pool_hint (spec 2026-12-08-01)

-- ==========================================================================
-- SECTION: incident-targets (spec 2026-12-07-01, issue #1272)
-- ==========================================================================
-- incident_targets: checks and check groups a declared incident covers (issue #1272).
-- Exactly one of check_uid / check_group_uid is set. A group row covers the
-- group's checks live. Rows are inserted and deleted, never updated.
create table if not exists incident_targets (
  uid              text primary key,
  organization_uid text not null references organizations(uid) on delete cascade, -- owning organization
  incident_uid     text not null references incidents(uid) on delete cascade, -- declared incident that covers the target
  check_uid        text references checks(uid) on delete cascade, -- check covered; NULL when the row targets a group
  check_group_uid  text references check_groups(uid) on delete cascade, -- check group covered (its checks, resolved live); NULL when the row targets one check
  created_at       text not null default (datetime('now')),
  created_by_uid   text references users(uid) on delete set null, -- user who added the target; NULL for a caller without a user
  constraint incident_targets_one_target
    check ((check_uid is null) <> (check_group_uid is null))
);
create unique index if not exists uq_incident_targets_check
  on incident_targets (incident_uid, check_uid) where check_uid is not null;
create unique index if not exists uq_incident_targets_group
  on incident_targets (incident_uid, check_group_uid) where check_group_uid is not null;
create index if not exists incident_targets_check_idx
  on incident_targets (check_uid) where check_uid is not null;
create index if not exists incident_targets_group_idx
  on incident_targets (check_group_uid) where check_group_uid is not null;

-- Backfill: the single check and the single group every existing declared
-- incident named move to target rows. Re-runnable (where not exists). SQLite
-- has no uuid generator: the uid is a random 128-bit hex value in uuid form.
insert into incident_targets (uid, organization_uid, incident_uid, check_uid, created_at)
select lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' ||
             substr('89ab', 1 + (abs(random()) % 4), 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6))),
       i.organization_uid, i.uid, i.check_uid, i.created_at
from incidents i
where i.source = 'declared'
  and i.check_uid is not null
  and exists (select 1 from checks c where c.uid = i.check_uid)
  and not exists (
    select 1 from incident_targets t where t.incident_uid = i.uid and t.check_uid = i.check_uid
  );

insert into incident_targets (uid, organization_uid, incident_uid, check_group_uid, created_at)
select lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' ||
             substr('89ab', 1 + (abs(random()) % 4), 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6))),
       i.organization_uid, i.uid, i.check_group_uid, i.created_at
from incidents i
where i.source = 'declared'
  and i.check_group_uid is not null
  and exists (select 1 from check_groups g where g.uid = i.check_group_uid)
  and not exists (
    select 1 from incident_targets t where t.incident_uid = i.uid and t.check_group_uid = i.check_group_uid
  );

-- ==========================================================================
-- SECTION: scheduling-review (spec 2026-12-08-01)
-- ==========================================================================
-- checks.phase_offset: stored phase (whole seconds, 0 <= v < period) that
-- replaces the uid-hash jitter once the daily scheduling_review moved the check.
alter table checks add column phase_offset integer; -- Stored phase in seconds; NULL = hash phase.
alter table checks add column phase_offset_source text; -- 'auto' (written by scheduling_review) or 'manual'; NULL when no offset.
alter table checks add column phase_offset_moved_at text; -- When scheduling_review last moved the check (7-day cooldown).
-- workers: self-reported capacity, NULL = unknown (a worker predating the field).
alter table workers add column pool_size integer; -- Runner pool size (server.check_worker.nb after defaulting).
alter table workers add column fast_lane_reserved integer; -- Runner slots reserved for the fast lane.
alter table workers add column max_pool_hint integer; -- Largest pool the worker's host memory suggests.
