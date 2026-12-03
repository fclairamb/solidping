-- v0.63.0 — sqlite twin of the Postgres 049_v0_63_0 migration (048 is a Postgres-only index migration).
--
--   SECTION: check-deleted-incident-race   resolve the active incidents an in-flight result opened on a check while it was being deleted (spec 2026-12-03-02)
--   SECTION: publication-component-impacts   incident_publication_impacts, the per-component impact levels of a status page incident (spec 2026-12-03-03, issue #1119)
--   SECTION: section-collapsed-by-default   status_page_sections.collapsed_by_default, the public page starts the section closed (spec 2026-12-03-03, issue #1212)

-- ==========================================================================
-- SECTION: check-deleted-incident-race (spec 2026-12-03-02)
-- ==========================================================================
-- Twin of the Postgres section: resolve every active incident whose check is
-- soft-deleted, as of the check's deletion (never before the incident
-- started), resolution_type 'check_deleted'. Data only, re-runnable.
update incidents
   set state = 2,
       resolved_at = max(
         (select c.deleted_at from checks c where c.uid = incidents.check_uid),
         started_at
       ),
       resolution_type = 'check_deleted',
       updated_at = datetime('now')
 where state = 1
   and deleted_at is null
   and exists (
     select 1 from checks c
      where c.uid = incidents.check_uid
        and c.deleted_at is not null
   );

-- ==========================================================================
-- SECTION: publication-component-impacts (spec 2026-12-03-03, issue #1119)
-- ==========================================================================
-- Twin of the Postgres section: per-component impact levels of a status page
-- incident. ended_at NULL is the current level; at most one open row per
-- (publication, component), enforced by the partial unique index.
create table if not exists incident_publication_impacts (
  uid                      text primary key,
  organization_uid         text not null references organizations(uid) on delete cascade,
  incident_publication_uid text not null references incident_publications(uid) on delete cascade,
  status_page_resource_uid text not null references status_page_resources(uid) on delete cascade,
  impact                   text not null
                             check (impact in ('operational', 'degraded_performance', 'partial_outage', 'major_outage')),
  started_at               text not null default (datetime('now')),
  ended_at                 text,
  previous_impact          text not null default 'operational'
                             check (previous_impact in ('operational', 'degraded_performance', 'partial_outage', 'major_outage')),
  status_update_uid        text references status_updates(uid) on delete set null,
  set_by_uid               text references users(uid) on delete set null,
  set_by                   text check (set_by in ('user', 'api_token'))
);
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
alter table status_page_sections add column collapsed_by_default boolean not null default false;
