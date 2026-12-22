-- v0.77.0 — Postgres migration.
--
-- Frozen once tagged, like every migration: a later change goes in 066.
--
--   SECTION: username-sign-in   users.username — issue #1751

-- ==========================================================================
-- SECTION: username-sign-in
-- ==========================================================================
-- Optional handle accepted at password sign-in next to the email. The unique
-- index is also what a sign-in looks the name up through.
alter table users add column if not exists username text
    constraint users_username_lowercase check (username = lower(username));

--bun:split

comment on column users.username is 'Optional name accepted at password sign-in instead of the email: 3 to 32 characters, always lowercase (users_username_lowercase), unique among live users. NULL means the user has none.';

--bun:split

create unique index if not exists users_username_idx on users (username) where deleted_at is null;
