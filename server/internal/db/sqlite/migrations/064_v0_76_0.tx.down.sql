-- v0.76.0 — SQLite rollback (parity only; downs are never run in production).

-- SECTION: inverted-checks
alter table checks drop column inverted;
