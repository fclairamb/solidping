-- v0.66.0 — sqlite rollback (parity only; downs are never run in production).
--
-- Plain .down.sql, not .tx: restoring the old two-target check constraint
-- rebuilds status_page_resources again, with foreign keys off (see the up).

-- SECTION: status-page-aggregates
PRAGMA foreign_keys=OFF;

--bun:split

drop table if exists status_page_resource_members;

-- Aggregate rows cannot satisfy the old constraint.
delete from status_page_resources where selector is not null;

drop table if exists status_page_resources_old;

create table status_page_resources_old (
  uid                 text primary key,
  section_uid         text not null references status_page_sections(uid) on delete cascade,
  check_uid           text references checks(uid) on delete cascade,
  check_group_uid     text references check_groups(uid) on delete cascade,
  public_name         text,
  explanation         text,
  position            integer not null default 0,
  created_at          text not null default (datetime('now')),
  updated_at          text not null default (datetime('now')),
  auto_publish        integer,
  managed_by_selector boolean not null default false,
  check ((check_uid is not null and check_group_uid is null)
      or (check_uid is null and check_group_uid is not null))
);

insert into status_page_resources_old (
  uid, section_uid, check_uid, check_group_uid, public_name, explanation, position,
  created_at, updated_at, auto_publish, managed_by_selector
)
select
  uid, section_uid, check_uid, check_group_uid, public_name, explanation, position,
  created_at, updated_at, auto_publish, managed_by_selector
from status_page_resources;

drop table status_page_resources;
alter table status_page_resources_old rename to status_page_resources;

create unique index status_page_resources_section_check_idx
  on status_page_resources (section_uid, check_uid) where check_uid is not null;
create unique index status_page_resources_section_group_idx
  on status_page_resources (section_uid, check_group_uid) where check_group_uid is not null;
create index status_page_resources_check_idx
  on status_page_resources (check_uid) where check_uid is not null;
create index status_page_resources_group_idx
  on status_page_resources (check_group_uid) where check_group_uid is not null;

--bun:split

PRAGMA foreign_keys=ON;
