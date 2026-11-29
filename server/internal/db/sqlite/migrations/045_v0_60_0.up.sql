-- v0.60.0 — sqlite migration.
--
--   SECTION: declared-incidents   incidents.check_uid nullable, incidents.source, post-mortem columns
--
-- Plain .up.sql, not .tx: SQLite cannot drop a NOT NULL constraint, so the
-- incidents table is rebuilt, and that needs PRAGMA foreign_keys=OFF, which is
-- a no-op inside a transaction (same technique as 005_v0_4_0). The PRAGMA
-- statements are isolated with --bun:split so they run in autocommit; the
-- RENAME repoints nothing (every child already references "incidents").

-- ==========================================================================
-- SECTION: declared-incidents
-- ==========================================================================
-- A human can declare an incident from Slack or the API (spec 2026-11-29-04):
-- "payments are slow" has no failing check behind it, so check_uid becomes
-- optional, and `source` tells the check pipeline which incidents are its own
-- (a declared incident is never auto-resolved by a successful result). The
-- post-mortem is one markdown document per incident.
PRAGMA foreign_keys=OFF;

--bun:split

-- incidents: a period when a check was down, or an incident a human declared
create table incidents_new (
  uid                      text primary key,
  organization_uid         text not null references organizations(uid) on delete cascade, -- Owning organization
  check_uid                text references checks(uid) on delete cascade, -- Failing check. NULL only on a declared incident that names no check
  region                   text, -- Region where the failure occurred
  state                    integer not null default 1, -- Incident state: 1=active, 2=resolved
  started_at               text not null, -- When the check first started failing
  resolved_at              text, -- When the check recovered. NULL means still ongoing
  escalated_at             text, -- When escalation was triggered. NULL if not yet escalated
  acknowledged_at          text, -- When someone acknowledged the incident
  acknowledged_by          text references users(uid), -- User who acknowledged the incident
  failure_count            integer not null default 1, -- Total number of consecutive failures during this incident
  relapse_count            integer not null default 0, -- Number of times this incident was reopened after brief recoveries
  last_reopened_at         text, -- When this incident was last reopened. NULL if never reopened
  title                    text, -- Auto-generated title (e.g., "my-api-check is down")
  description              text, -- Human-readable description of what happened
  details                  text, -- Structured data about the incident (error messages, affected metrics)
  check_group_uid          text references check_groups(uid) on delete set null,
  snoozed_until            text, -- NULL = not snoozed. Sweeper unsnoozes when NOW() > snoozed_until
  snoozed_by               text,
  snooze_reason            text,
  resolved_by              text,
  resolution_type          text, -- auto | manual | expired. NULL until resolved_at is set
  caused_by_incident_uid   text references incidents(uid) on delete set null, -- Root-cause incident this one was rolled up under at open time
  paging_suppressed        integer not null default 0, -- 1 when notifications/escalation must skip
  created_at               text not null default (datetime('now')),
  updated_at               text not null default (datetime('now')),
  deleted_at               text,
  number                   bigint not null default 0, -- Per-org incident number (#42)
  kind                     text not null default 'check', -- check | slo_burn | degraded
  slo_uid                  text references slos(uid) on delete set null,
  slo_alert_policy_uid     text references slo_alert_policies(uid) on delete set null,
  flap_level               integer not null default 0,
  reminder_count           integer not null default 0, -- reminders sent, bumped by compare-and-set
  last_reminder_at         text, -- when the last reminder went out; NULL: none yet
  title_i18n               text,
  source                   text not null default 'check' check (source in ('check', 'declared')), -- check (pipeline, auto-resolved) | declared (a human, only a human resolves it)
  postmortem               text, -- Markdown post-mortem. NULL: none written yet
  postmortem_updated_at    text, -- When the post-mortem was last saved. NULL: no post-mortem
  postmortem_updated_by    text references users(uid) on delete set null -- User who last saved the post-mortem
);

insert into incidents_new (
  uid, organization_uid, check_uid, region, state, started_at, resolved_at, escalated_at,
  acknowledged_at, acknowledged_by, failure_count, relapse_count, last_reopened_at, title,
  description, details, check_group_uid, snoozed_until, snoozed_by, snooze_reason, resolved_by,
  resolution_type, caused_by_incident_uid, paging_suppressed, created_at, updated_at, deleted_at,
  number, kind, slo_uid, slo_alert_policy_uid, flap_level, reminder_count, last_reminder_at, title_i18n
)
select
  uid, organization_uid, check_uid, region, state, started_at, resolved_at, escalated_at,
  acknowledged_at, acknowledged_by, failure_count, relapse_count, last_reopened_at, title,
  description, details, check_group_uid, snoozed_until, snoozed_by, snooze_reason, resolved_by,
  resolution_type, caused_by_incident_uid, paging_suppressed, created_at, updated_at, deleted_at,
  number, kind, slo_uid, slo_alert_policy_uid, flap_level, reminder_count, last_reminder_at, title_i18n
from incidents;

drop table incidents;
alter table incidents_new rename to incidents;

create index incidents_organization_check_started_at_idx on incidents (organization_uid, check_uid, started_at desc);
create index idx_incidents_org_check_state on incidents (organization_uid, check_uid, state) where state = 1;
create index idx_incidents_org_started on incidents (organization_uid, started_at desc);
create index idx_incidents_org_state_started on incidents (organization_uid, state, started_at desc);
create index idx_incidents_check_resolved on incidents (check_uid, resolved_at desc) where state = 2 and deleted_at is null;
create index idx_incidents_active_by_group on incidents (check_group_uid, state) where check_group_uid is not null and deleted_at is null;
create index idx_incidents_snoozed_until on incidents (snoozed_until) where snoozed_until is not null and deleted_at is null;
create index idx_incidents_caused_by on incidents (caused_by_incident_uid) where caused_by_incident_uid is not null and deleted_at is null;
create unique index uq_active_group_incident on incidents (organization_uid, check_group_uid)
  where state = 1 and check_group_uid is not null and deleted_at is null;
create unique index incidents_organization_number_idx on incidents (organization_uid, number);
create unique index uq_active_slo_burn_incident on incidents (slo_uid, slo_alert_policy_uid)
  where state = 1 and kind = 'slo_burn' and deleted_at is null;
create index idx_incidents_kind_check_uid on incidents (kind, check_uid) where deleted_at is null;
create unique index uq_active_degraded_incident on incidents (check_uid)
  where state = 1 and kind = 'degraded' and deleted_at is null;
create index idx_incidents_org_source_active on incidents (organization_uid, source)
  where state = 1 and deleted_at is null;

--bun:split

PRAGMA foreign_keys=ON;
