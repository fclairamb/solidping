-- v0.78.0 — Postgres rollback (parity only; downs are never run in production).

-- SECTION: user-contact-value-private
alter table user_contacts drop column if exists value_private;

--bun:split

-- SECTION: agent-description
alter table agents drop column description;
