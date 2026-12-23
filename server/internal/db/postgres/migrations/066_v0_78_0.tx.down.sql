-- v0.78.0 — Postgres rollback (parity only; downs are never run in production).

-- SECTION: user-contact-value-private
alter table user_contacts drop column if exists value_private;
