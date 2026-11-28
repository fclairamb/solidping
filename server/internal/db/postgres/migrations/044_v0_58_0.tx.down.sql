-- v0.58.0 — postgres rollback (parity only; downs are never run in production).

-- SECTION: results-archived
alter table results drop column if exists archived;
