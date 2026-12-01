-- v0.61.0 — sqlite migration.
--
--   SECTION: maintenance-publishing   maintenance windows published on chosen status pages (spec 2026-12-01-03)
--   SECTION: agent-self-update        workers.agent_runtime / self_updated / image_version (spec 2026-12-01-05)

-- ==========================================================================
-- SECTION: maintenance-publishing
-- ==========================================================================
-- A window is public only where an operator picked a page: the join table is
-- the single source (it replaces the implicit "page shows the window's checks"
-- rule of v0.57.0). notify_subscribers / subscribers_notified_at drive the
-- one-shot subscriber mail; the two page columns are the block horizons
-- (days, 0 hides the block).
create table maintenance_window_status_pages (
  maintenance_window_uid text not null references maintenance_windows(uid) on delete cascade, -- Published window
  status_page_uid        text not null references status_pages(uid) on delete cascade, -- Page it is published on
  created_at             text not null default (datetime('now')),
  primary key (maintenance_window_uid, status_page_uid)
);

create index idx_mwsp_status_page on maintenance_window_status_pages (status_page_uid);

alter table maintenance_windows add column notify_subscribers boolean not null default 0; -- Notify the subscribers of the selected pages once, at publication
alter table maintenance_windows add column subscribers_notified_at text; -- When subscribers were notified; NULL = not yet

alter table status_pages add column maintenance_upcoming_days integer not null default 7; -- Days ahead an upcoming maintenance is shown (0 hides the block)
alter table status_pages add column maintenance_past_days integer not null default 7; -- Days back a past maintenance is shown (0 hides the block)

--bun:split

-- Backfill: upgrading changes nothing visible. Every not-yet-ended window is
-- linked to every page that currently shows one of its targeted checks or
-- groups. Backfilled links never notify (notify_subscribers stays false).
insert into maintenance_window_status_pages (maintenance_window_uid, status_page_uid, created_at)
select distinct mw.uid, sp.uid, datetime('now')
from maintenance_windows mw
join status_pages sp on sp.organization_uid = mw.organization_uid and sp.deleted_at is null
where mw.deleted_at is null
  and (
    (mw.recurrence = 'none' and mw.end_at > datetime('now'))
    or (mw.recurrence <> 'none' and (mw.recurrence_end is null or mw.recurrence_end > datetime('now')))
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
alter table workers add column agent_runtime text; -- Where the agent runs: kubernetes, docker, podman or binary. NULL = not reported
alter table workers add column self_updated  integer not null default 0; -- The agent runs a binary it downloaded on an upgrade request
alter table workers add column image_version text; -- Version of the image under a self-updated agent. NULL otherwise

--bun:split

-- ==========================================================================
-- SECTION: integration-last-delivery-error
-- ==========================================================================
create index if not exists idx_in_connection on incident_notifications (connection_uid, created_at desc) where connection_uid is not null;
