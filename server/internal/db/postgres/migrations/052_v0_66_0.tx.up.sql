-- v0.66.0 — postgres migration.
--
--   SECTION: incident-targets   incident_targets, the checks and check groups a declared incident covers (spec 2026-12-07-01, issue #1272)

-- ==========================================================================
-- SECTION: incident-targets (spec 2026-12-07-01, issue #1272)
-- ==========================================================================
-- One row per check or check group a declared incident covers. A group row
-- covers the group's checks live. Rows are inserted and deleted, never
-- updated. Additive only and re-runnable.
create table if not exists incident_targets (
  uid              uuid primary key default gen_random_uuid(),
  organization_uid uuid not null references organizations(uid) on delete cascade,
  incident_uid     uuid not null references incidents(uid) on delete cascade,
  check_uid        uuid references checks(uid) on delete cascade,
  check_group_uid  uuid references check_groups(uid) on delete cascade,
  created_at       timestamptz not null default now(),
  created_by_uid   uuid references users(uid) on delete set null,
  constraint incident_targets_one_target
    check ((check_uid is null) <> (check_group_uid is null))
);
comment on table incident_targets is 'Checks and check groups a declared incident covers (issue #1272). Exactly one of check_uid / check_group_uid is set.';
comment on column incident_targets.organization_uid is 'Owning organization.';
comment on column incident_targets.incident_uid is 'Declared incident that covers the target.';
comment on column incident_targets.check_uid is 'Check covered. NULL when the row targets a group.';
comment on column incident_targets.check_group_uid is 'Check group covered (all its checks, resolved live). NULL when the row targets one check.';
comment on column incident_targets.created_by_uid is 'User who added the target; NULL for a caller without a user.';
create unique index if not exists uq_incident_targets_check
  on incident_targets (incident_uid, check_uid) where check_uid is not null;
create unique index if not exists uq_incident_targets_group
  on incident_targets (incident_uid, check_group_uid) where check_group_uid is not null;
create index if not exists incident_targets_check_idx
  on incident_targets (check_uid) where check_uid is not null;
create index if not exists incident_targets_group_idx
  on incident_targets (check_group_uid) where check_group_uid is not null;

-- Backfill: the single check and the single group every existing declared
-- incident named move to target rows. Re-runnable (where not exists).
insert into incident_targets (organization_uid, incident_uid, check_uid, created_at)
select i.organization_uid, i.uid, i.check_uid, i.created_at
from incidents i
where i.source = 'declared'
  and i.check_uid is not null
  and exists (select 1 from checks c where c.uid = i.check_uid)
  and not exists (
    select 1 from incident_targets t where t.incident_uid = i.uid and t.check_uid = i.check_uid
  );

insert into incident_targets (organization_uid, incident_uid, check_group_uid, created_at)
select i.organization_uid, i.uid, i.check_group_uid, i.created_at
from incidents i
where i.source = 'declared'
  and i.check_group_uid is not null
  and exists (select 1 from check_groups g where g.uid = i.check_group_uid)
  and not exists (
    select 1 from incident_targets t where t.incident_uid = i.uid and t.check_group_uid = i.check_group_uid
  );
