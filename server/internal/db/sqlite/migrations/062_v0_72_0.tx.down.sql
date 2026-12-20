-- v0.72.0 — SQLite rollback (parity only; downs are never run in production).

-- SECTION: check-disabled-at
alter table checks drop column disabled_at;
