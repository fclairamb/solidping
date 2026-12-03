-- v0.63.0 — postgres migration.
--
--   SECTION: check-deleted-incident-race   resolve the active incidents an in-flight result opened on a check while it was being deleted (spec 2026-12-03-02)
--   SECTION: publication-component-impacts   incident_publication_impacts, the per-component impact levels of a status page incident (spec 2026-12-03-03, issue #1119)
--   SECTION: section-collapsed-by-default   status_page_sections.collapsed_by_default, the public page starts the section closed (spec 2026-12-03-03, issue #1212)

-- ==========================================================================
-- SECTION: check-deleted-incident-race (spec 2026-12-03-02)
-- ==========================================================================
-- The guard that kept an in-flight result from opening an incident on a
-- deleted check read deleted_at before the insert, so a DeleteCheck committing
-- in between left an active incident on a deleted check that nothing would
-- ever resolve. The open now locks the check row; this closes the orphans that
-- race already left, as of the check's deletion (never before the incident
-- started). Data only, no notification is sent. Re-runnable: a second run
-- finds no active orphan.
update incidents i
   set state = 2,
       resolved_at = greatest(c.deleted_at, i.started_at),
       resolution_type = 'check_deleted',
       updated_at = now()
  from checks c
 where c.uid = i.check_uid
   and c.deleted_at is not null
   and i.state = 1
   and i.deleted_at is null;

-- ==========================================================================
-- SECTION: publication-component-impacts (spec 2026-12-03-03, issue #1119)
-- ==========================================================================
-- One row per (publication, component, period): the impact level declared on a
-- status page component while a public incident is open. ended_at NULL is the
-- current level; a change closes the open row and opens the next one. Additive
-- only (the previous release never reads this table) and re-runnable.
create table if not exists incident_publication_impacts (
  uid                      uuid primary key default gen_random_uuid(),
  organization_uid         uuid not null references organizations(uid) on delete cascade,
  incident_publication_uid uuid not null references incident_publications(uid) on delete cascade,
  status_page_resource_uid uuid not null references status_page_resources(uid) on delete cascade,
  impact                   text not null
                             check (impact in ('operational', 'degraded_performance', 'partial_outage', 'major_outage')),
  started_at               timestamptz not null default now(),
  ended_at                 timestamptz,
  previous_impact          text not null default 'operational'
                             check (previous_impact in ('operational', 'degraded_performance', 'partial_outage', 'major_outage')),
  status_update_uid        uuid references status_updates(uid) on delete set null,
  set_by_uid               uuid references users(uid) on delete set null,
  set_by                   text check (set_by in ('user', 'api_token'))
);
comment on table incident_publication_impacts is 'Per-component impact levels of a status page incident (spec 2026-12-03-03). ended_at NULL = the current level.';
comment on column incident_publication_impacts.previous_impact is 'Level this row replaced (operational when the component was not affected yet): the from side of the timeline change.';
comment on column incident_publication_impacts.set_by_uid is 'User who declared the level; NULL when the auto-publish automation wrote it or the caller had no user (see set_by).';
comment on column incident_publication_impacts.set_by is 'Kind of caller who declared the level (user, or api_token for a caller without a user); NULL only for the automation, which never overwrites a level whose set_by is set. Survives the user''s deletion, unlike set_by_uid.';
comment on column incident_publication_impacts.status_update_uid is 'Timeline update that made the change, NULL for a change made outside an update.';
create index if not exists incident_publication_impacts_pub_idx on incident_publication_impacts (incident_publication_uid, ended_at);
create index if not exists incident_publication_impacts_resource_idx on incident_publication_impacts (status_page_resource_uid, ended_at);
create unique index if not exists uq_incident_publication_impacts_open
  on incident_publication_impacts (incident_publication_uid, status_page_resource_uid)
  where ended_at is null;

-- ==========================================================================
-- SECTION: section-collapsed-by-default (spec 2026-12-03-03, issue #1212)
-- ==========================================================================
-- Display setting: the public page starts the section closed unless it is not
-- fully operational. Existing sections stay expanded.
alter table status_page_sections add column if not exists collapsed_by_default boolean not null default false;
