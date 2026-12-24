-- v0.78.0 — Postgres migration.
--
-- Frozen once tagged, like every migration: a later change goes in 067.
--
--   SECTION: agent-description   agents.description
--   SECTION: user-contact-value-private   user_contacts.value_private — the
--                                          sealed credential part of webpush /
--                                          pushover contact values
--   SECTION: check-job-lease-token   check_jobs.lease_token

-- ==========================================================================
-- SECTION: agent-description
-- ==========================================================================
-- What an agent says it is, in the first message of each connection.
alter table agents add column if not exists description jsonb;

--bun:split

comment on column agents.description is
  'What the agent says it is: device (hardware model), software, checkTypes and capabilities. Both lists are closed: a name that is missing is something the agent cannot do. NULL = an agent that predates the description, which can do everything the usual agent does. Its version is in workers.version.';

--bun:split

-- ==========================================================================
-- SECTION: user-contact-value-private
-- ==========================================================================
-- Web push subscriptions carry keys.auth (the application-server secret that
-- authenticates pushes) and pushover_user values are bearer user keys. Both
-- lived in user_contacts.value, which the envelope-encryption registry did
-- not seal. value_private holds the sealed credential part; NULL for
-- non-secret types and for pre-fix rows until the startup backfill runs.
alter table user_contacts add column if not exists value_private text;

--bun:split

comment on column user_contacts.value_private is 'Sealed envelope of the credential part of value for secret-bearing contact types: a web push subscription''s keys.auth, or the whole pushover_user key. NULL for non-secret types and for rows not yet split by the startup backfill.';

--bun:split

-- ==========================================================================
-- SECTION: check-job-lease-token
-- ==========================================================================
-- Every runner of a worker shares its UID, so lease_worker_uid does not say
-- which claim a release belongs to: a run that outlived its lease used to
-- release the lease of the next run of the same job.
alter table check_jobs add column if not exists lease_token text;

--bun:split

comment on column check_jobs.lease_token is 'Random ID of the claim that holds the lease: a release must present it. NULL if unleased, or leased by a version that predates it.';
