-- v0.78.0 — Postgres rollback (parity only; downs are never run in production).

-- SECTION: check-job-lease-token
alter table check_jobs drop column if exists lease_token;

--bun:split

-- SECTION: user-contact-value-private
alter table user_contacts drop column if exists value_private;

--bun:split

-- SECTION: agent-description
alter table agents drop column description;
