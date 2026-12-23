-- v0.78.0 — Postgres rollback (parity only; downs are never run in production).

-- SECTION: agent-description
alter table agents drop column description;
