-- v0.66.0 — postgres migration.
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
  uid              uuid primary key default gen_random_uuid(),
  organization_uid uuid not null references organizations(uid) on delete cascade,
  slug             text not null,
  name             text not null,
  description      text,
  created_at       timestamptz not null default now(),
  updated_at       timestamptz not null default now(),
  deleted_at       timestamptz,
  constraint teams_slug_format check (slug ~ '^[a-z][a-z0-9-]{2,99}$')
);
comment on table teams is 'Named list of organization members, linked to entities with a view or edit right (spec 2026-12-08-03).';
create unique index if not exists uq_teams_org_slug
  on teams (organization_uid, slug) where deleted_at is null;

create table if not exists team_members (
  uid              uuid primary key default gen_random_uuid(),
  organization_uid uuid not null references organizations(uid) on delete cascade,
  team_uid         uuid not null references teams(uid) on delete cascade,
  user_uid         uuid not null references users(uid) on delete cascade,
  created_at       timestamptz not null default now()
);
comment on table team_members is 'Members of a team. Only members of the organization count: a removed member keeps no right.';
create unique index if not exists uq_team_members_team_user on team_members (team_uid, user_uid);
create index if not exists team_members_user_idx on team_members (organization_uid, user_uid);

-- entity_uid has no foreign key: the link is generic over entity types. A link
-- to a deleted entity grants nothing, because rights are resolved against the
-- live entities.
create table if not exists team_links (
  uid              uuid primary key default gen_random_uuid(),
  organization_uid uuid not null references organizations(uid) on delete cascade,
  team_uid         uuid not null references teams(uid) on delete cascade,
  entity_type      text not null,
  entity_uid       uuid not null,
  access           text not null,
  created_at       timestamptz not null default now(),
  updated_at       timestamptz not null default now(),
  constraint team_links_entity_type check (entity_type in ('check_group')),
  constraint team_links_access check (access in ('view', 'edit'))
);
comment on table team_links is 'Right (view or edit) a team holds on an entity of the organization. Only adds to the organization role.';
create unique index if not exists uq_team_links_team_entity on team_links (team_uid, entity_type, entity_uid);
create index if not exists team_links_entity_idx on team_links (organization_uid, entity_type, entity_uid);
