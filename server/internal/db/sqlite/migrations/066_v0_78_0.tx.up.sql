-- v0.78.0 — SQLite migration.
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
-- What an agent says it is, in the first message of each connection: device
-- (hardware model), software, checkTypes and capabilities. Both lists are closed.
-- null: an agent that predates the description. Its version is in workers.version.
alter table agents add column description text;

--bun:split

-- ==========================================================================
-- SECTION: user-contact-value-private
-- ==========================================================================
-- Web push subscriptions carry keys.auth (the application-server secret that
-- authenticates pushes) and pushover_user values are bearer user keys. Both
-- lived in user_contacts.value, which the envelope-encryption registry did
-- not seal. value_private holds the sealed credential part; NULL for
-- non-secret types and for pre-fix rows until the startup backfill runs.
alter table user_contacts add column value_private text;

--bun:split

-- ==========================================================================
-- SECTION: check-job-lease-token
-- ==========================================================================
-- Every runner of a worker shares its UID, so lease_worker_uid does not say
-- which claim a release belongs to: a run that outlived its lease used to
-- release the lease of the next run of the same job.
-- lease_token: random ID of the claim that holds the lease, which a release must
-- present. null: unleased, or leased by a version that predates it.
alter table check_jobs add column lease_token text;
