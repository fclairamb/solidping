-- v0.60.0 — postgres migration.
--
--   SECTION: declared-incidents   incidents.check_uid nullable, incidents.source, post-mortem columns

-- ==========================================================================
-- SECTION: declared-incidents
-- ==========================================================================
-- A human can declare an incident from Slack or the API (spec 2026-11-29-04):
-- "payments are slow" has no failing check behind it, so check_uid becomes
-- optional, and `source` tells the check pipeline which incidents are its own
-- (a declared incident is never auto-resolved by a successful result). Every
-- existing row is a check incident. The post-mortem is one markdown document
-- per incident.
alter table incidents alter column check_uid drop not null;

alter table incidents add column if not exists source text not null default 'check';

alter table incidents drop constraint if exists incidents_source_check;

alter table incidents add constraint incidents_source_check check (source in ('check', 'declared'));

alter table incidents add column if not exists postmortem text;

alter table incidents add column if not exists postmortem_updated_at timestamptz;

alter table incidents add column if not exists postmortem_updated_by uuid references users(uid) on delete set null;

create index if not exists idx_incidents_org_source_active
  on incidents (organization_uid, source)
  where state = 1 and deleted_at is null;

comment on column incidents.check_uid is
  'Failing check. NULL only on a declared incident (source = declared) that names no check.';

comment on column incidents.source is
  'Who opened the incident: check (the check pipeline, auto-resolved on recovery) | declared (a human, only a human resolves it).';

comment on column incidents.postmortem is
  'Markdown post-mortem, one per incident. NULL: none written yet.';

comment on column incidents.postmortem_updated_at is
  'When the post-mortem was last saved. NULL: no post-mortem.';

comment on column incidents.postmortem_updated_by is
  'User who last saved the post-mortem. NULL: none, or the user was deleted.';
