-- v0.61.0 — postgres migration.
--
--   SECTION: maintenance-publishing   maintenance windows published on chosen status pages (spec 2026-12-01-03)
--   SECTION: agent-self-update        workers.agent_runtime / self_updated / image_version (spec 2026-12-01-05)

-- ==========================================================================
-- SECTION: maintenance-publishing
-- ==========================================================================
create table maintenance_window_status_pages (
  maintenance_window_uid uuid not null references maintenance_windows(uid) on delete cascade,
  status_page_uid        uuid not null references status_pages(uid) on delete cascade,
  created_at             timestamptz not null default now(),
  primary key (maintenance_window_uid, status_page_uid)
);

create index idx_mwsp_status_page on maintenance_window_status_pages (status_page_uid);

comment on table maintenance_window_status_pages is 'Status pages a maintenance window is published on. The single source of what a public page announces.';

alter table maintenance_windows add column notify_subscribers boolean not null default false;
alter table maintenance_windows add column subscribers_notified_at timestamptz;
comment on column maintenance_windows.notify_subscribers is 'Notify the subscribers of the selected pages once, at publication.';
comment on column maintenance_windows.subscribers_notified_at is 'When subscribers were notified; NULL = not yet.';

alter table status_pages add column maintenance_upcoming_days integer not null default 7;
alter table status_pages add column maintenance_past_days integer not null default 7;
comment on column status_pages.maintenance_upcoming_days is 'Days ahead an upcoming maintenance is shown (0 hides the block).';
comment on column status_pages.maintenance_past_days is 'Days back a past maintenance is shown (0 hides the block).';

--bun:split

-- Backfill: every not-yet-ended window is linked to every page that currently
-- shows one of its targeted checks or groups. Never notifies.
insert into maintenance_window_status_pages (maintenance_window_uid, status_page_uid, created_at)
select distinct mw.uid, sp.uid, now()
from maintenance_windows mw
join status_pages sp on sp.organization_uid = mw.organization_uid and sp.deleted_at is null
where mw.deleted_at is null
  and (
    (mw.recurrence = 'none' and mw.end_at > now())
    or (mw.recurrence <> 'none' and (mw.recurrence_end is null or mw.recurrence_end > now()))
  )
  and exists (
    select 1
    from status_page_sections s
    join status_page_resources r on r.section_uid = s.uid
    join maintenance_window_checks mwc on mwc.maintenance_window_uid = mw.uid
    where s.status_page_uid = sp.uid and s.deleted_at is null
      and (
        r.check_uid = mwc.check_uid
        or r.check_group_uid = mwc.check_group_uid
        or r.check_uid in (select c.uid from checks c where c.check_group_uid = mwc.check_group_uid)
        or r.check_group_uid in (select c.check_group_uid from checks c where c.uid = mwc.check_uid)
      )
  );

--bun:split

-- ==========================================================================
-- SECTION: agent-self-update
-- ==========================================================================
alter table workers add column agent_runtime text;
alter table workers add column self_updated  boolean not null default false;
alter table workers add column image_version text;
comment on column workers.agent_runtime is 'Where the agent runs: kubernetes, docker, podman or binary. NULL = not reported.';
comment on column workers.self_updated is 'The agent runs a binary it downloaded on an upgrade request, not its image''s own.';
comment on column workers.image_version is 'Version of the image under a self-updated agent. NULL otherwise.';

--bun:split

-- ==========================================================================
-- SECTION: integration-last-delivery-error
-- ==========================================================================
create index if not exists idx_in_connection on incident_notifications (connection_uid, created_at desc) where connection_uid is not null;
