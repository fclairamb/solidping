-- v0.72.0 — Postgres rollback (parity only; downs are never run in production).

-- SECTION: check-disabled-at
alter table checks drop column if exists disabled_at;
