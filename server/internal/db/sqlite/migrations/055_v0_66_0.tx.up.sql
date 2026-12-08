-- v0.66.0 — sqlite migration.
--
--   SECTION: teams   teams, team_members, team_links: rights on check groups through teams (spec 2026-12-08-03, discussion #1257)

-- ==========================================================================
-- SECTION: teams (spec 2026-12-08-03, discussion #1257)
-- ==========================================================================
-- A team is a named list of members of the organization. A team is linked to
-- an entity of the organization with a right (view or edit). The organization
-- role stays the base and a link only adds to it. Additive only and
-- re-runnable.
create table if not exists teams (
  uid              text primary key,
  organization_uid text not null references organizations(uid) on delete cascade, -- owning organization
  slug             text not null, -- unique per organization among live teams
  name             text not null,
  description      text,
  created_at       text not null default (datetime('now')),
  updated_at       text not null default (datetime('now')),
  deleted_at       text,
  constraint teams_slug_format check (length(slug) between 3 and 100)
);
create unique index if not exists uq_teams_org_slug
  on teams (organization_uid, slug) where deleted_at is null;

create table if not exists team_members (
  uid              text primary key,
  organization_uid text not null references organizations(uid) on delete cascade, -- owning organization
  team_uid         text not null references teams(uid) on delete cascade,
  user_uid         text not null references users(uid) on delete cascade, -- counts only while a member of the organization
  created_at       text not null default (datetime('now'))
);
create unique index if not exists uq_team_members_team_user on team_members (team_uid, user_uid);
create index if not exists team_members_user_idx on team_members (organization_uid, user_uid);

-- entity_uid has no foreign key: the link is generic over entity types. A link
-- to a deleted entity grants nothing, because rights are resolved against the
-- live entities.
create table if not exists team_links (
  uid              text primary key,
  organization_uid text not null references organizations(uid) on delete cascade, -- owning organization
  team_uid         text not null references teams(uid) on delete cascade,
  entity_type      text not null, -- check_group today; status pages and others later
  entity_uid       text not null, -- the linked entity, no foreign key (generic)
  access           text not null, -- view or edit
  created_at       text not null default (datetime('now')),
  updated_at       text not null default (datetime('now')),
  constraint team_links_entity_type check (entity_type in ('check_group')),
  constraint team_links_access check (access in ('view', 'edit'))
);
create unique index if not exists uq_team_links_team_entity on team_links (team_uid, entity_type, entity_uid);
create index if not exists team_links_entity_idx on team_links (organization_uid, entity_type, entity_uid);
