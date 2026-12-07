-- v0.66.0 — postgres migration.
--
--   SECTION: status-page-aggregates   status_page_resources.selector (a third target kind), status_page_resource_members (spec 2026-12-06-02, issue #1273)

-- ==========================================================================
-- SECTION: status-page-aggregates (spec 2026-12-06-02, issue #1273)
-- ==========================================================================
-- A resource can now be an AGGREGATE: one public component rolled up from the
-- checks its selector picks (by labels or by hand), next to a check and a
-- check group. Exactly one of the three targets is set. The members are
-- materialized by the reconciler into status_page_resource_members; readers
-- never evaluate a selector.
--
-- Rolling-deploy compatible: the previous release only writes rows with a
-- check or a group, which satisfy the new constraint, and reads an aggregate
-- row as a row with neither target (it skips it).
alter table status_page_resources add column if not exists selector jsonb;
alter table status_page_resources drop constraint if exists status_page_resources_target_check;
alter table status_page_resources add constraint status_page_resources_target_check
  check (num_nonnulls(check_uid, check_group_uid, selector) = 1);

comment on table status_page_resources is
  'Checks, check groups or aggregates displayed within a status page section. Exactly one of check_uid, check_group_uid or selector is set.';
comment on column status_page_resources.selector is
  'Membership rule of an aggregate component: {"labels":{k:v,...}} (every non-internal check carrying all of them) or {"checkUids":[...]} (picked by hand). NULL when the resource targets a check or a group.';

create table if not exists status_page_resource_members (
  resource_uid uuid not null references status_page_resources(uid) on delete cascade,
  check_uid    uuid not null references checks(uid) on delete cascade,
  created_at   timestamptz not null default current_timestamp,
  primary key (resource_uid, check_uid)
);
create index if not exists status_page_resource_members_check_idx on status_page_resource_members (check_uid);

comment on table status_page_resource_members is
  'Checks of an aggregate status page resource, materialized from its selector by the reconciler. The only membership the read path uses.';
comment on column status_page_resource_members.resource_uid is 'Aggregate resource (status_page_resources.selector is set).';
comment on column status_page_resource_members.check_uid is 'Member check.';
