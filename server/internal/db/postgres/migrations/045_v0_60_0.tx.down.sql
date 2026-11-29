-- v0.60.0 — postgres rollback (parity only; downs are never run in production).

-- SECTION: declared-incidents
drop index if exists idx_incidents_org_source_active;
alter table incidents drop column if exists postmortem_updated_by;
alter table incidents drop column if exists postmortem_updated_at;
alter table incidents drop column if exists postmortem;
alter table incidents drop constraint if exists incidents_source_check;
alter table incidents drop column if exists source;
delete from incidents where check_uid is null;
alter table incidents alter column check_uid set not null;
