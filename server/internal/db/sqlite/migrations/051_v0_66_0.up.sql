-- v0.66.0 — sqlite migration.
--
--   SECTION: status-page-aggregates   status_page_resources.selector (a third target kind), status_page_resource_members (spec 2026-12-06-02, issue #1273)
--
-- Plain .up.sql, not .tx: SQLite cannot alter a check constraint, so
-- status_page_resources is rebuilt, and that needs PRAGMA foreign_keys=OFF,
-- which is a no-op inside a transaction (same technique as 009_v0_8_0 and
-- 045_v0_60_0). With foreign keys on, dropping status_page_resources would
-- cascade into incident_publication_impacts (049_v0_63_0) and delete every
-- declared impact. The PRAGMA statements are isolated with --bun:split so they
-- run in autocommit; the RENAME repoints nothing (every child already
-- references "status_page_resources").

-- ==========================================================================
-- SECTION: status-page-aggregates (spec 2026-12-06-02, issue #1273)
-- ==========================================================================
-- A resource can now be an AGGREGATE: one public component rolled up from
-- the checks its selector picks (by labels or by hand), next to a check and a
-- check group. Exactly one of the three targets is set. The members are
-- materialized by the reconciler, never computed while rendering.
PRAGMA foreign_keys=OFF;

--bun:split

drop table if exists status_page_resources_new;

-- status_page_resources: checks, check groups or aggregates displayed within a status page section
create table status_page_resources_new (
  uid                 text primary key,
  section_uid         text not null references status_page_sections(uid) on delete cascade, -- Parent section
  check_uid           text references checks(uid) on delete cascade, -- Individual check to display; NULL when targeting a group or an aggregate
  check_group_uid     text references check_groups(uid) on delete cascade, -- Check group shown as one aggregated component; NULL otherwise
  public_name         text, -- Override display name. NULL uses the check/group name (required for an aggregate)
  explanation         text, -- Optional description visible on the public status page
  position            integer not null default 0, -- Display order within the section (lower = higher)
  created_at          text not null default (datetime('now')),
  updated_at          text not null default (datetime('now')),
  auto_publish        integer, -- Per-resource auto-publish override. NULL = inherit the page
  managed_by_selector boolean not null default false, -- TRUE = materialized+owned by the section selector; FALSE = manual
  selector            text, -- Aggregate membership rule: {"labels":{k:v,...}} or {"checkUids":[...]}. NULL when targeting a check or a group
  check ((check_uid is not null) + (check_group_uid is not null) + (selector is not null) = 1)
);

insert into status_page_resources_new (
  uid, section_uid, check_uid, check_group_uid, public_name, explanation, position,
  created_at, updated_at, auto_publish, managed_by_selector
)
select
  uid, section_uid, check_uid, check_group_uid, public_name, explanation, position,
  created_at, updated_at, auto_publish, managed_by_selector
from status_page_resources;

drop table status_page_resources;
alter table status_page_resources_new rename to status_page_resources;

create unique index status_page_resources_section_check_idx
  on status_page_resources (section_uid, check_uid) where check_uid is not null;
create unique index status_page_resources_section_group_idx
  on status_page_resources (section_uid, check_group_uid) where check_group_uid is not null;
create index status_page_resources_check_idx
  on status_page_resources (check_uid) where check_uid is not null;
create index status_page_resources_group_idx
  on status_page_resources (check_group_uid) where check_group_uid is not null;

-- status_page_resource_members: the checks of an aggregate resource, materialized from its selector by the reconciler
create table if not exists status_page_resource_members (
  resource_uid text not null references status_page_resources(uid) on delete cascade, -- Aggregate resource
  check_uid    text not null references checks(uid) on delete cascade, -- Member check
  created_at   text not null default (datetime('now')),
  primary key (resource_uid, check_uid)
);
create index if not exists status_page_resource_members_check_idx on status_page_resource_members (check_uid);

--bun:split

PRAGMA foreign_keys=ON;
