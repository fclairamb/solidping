-- v0.70.0 — sqlite rollback.

-- SECTION: check-sample-state
alter table checks drop column sample_state;

-- SECTION: audit-stream-notices
-- (dropped with the table below)

-- SECTION: audit-streams
drop table if exists audit_streams;
