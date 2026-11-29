-- v0.60.0 — sqlite rollback (parity only; downs are never run in production).

-- SECTION: declared-incidents
-- The NOT NULL on check_uid is not restored: that would rebuild the table a
-- second time for a rollback nobody runs. Declared incidents without a check
-- are removed so the remaining rows match the old contract.
-- postmortem_updated_by stays: SQLite cannot drop a foreign-key column.
drop index if exists idx_incidents_org_source_active;
delete from incidents where check_uid is null;
alter table incidents drop column postmortem_updated_at;
alter table incidents drop column postmortem;
alter table incidents drop column source;
