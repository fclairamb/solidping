-- v0.77.0 — SQLite migration.
--
-- Frozen once tagged, like every migration: a later change goes in 066.
--
--   SECTION: username-sign-in   users.username — issue #1751

-- ==========================================================================
-- SECTION: username-sign-in
-- ==========================================================================
-- Optional handle accepted at password sign-in next to the email. The unique
-- index is also what a sign-in looks the name up through: its predicate must not
-- add "username is not null", or SQLite scans the table instead.
alter table users add column username text
    constraint users_username_lowercase check (username = lower(username)); -- lowercase sign-in name, 3 to 32 characters; NULL = the user has none

--bun:split

create unique index if not exists users_username_idx on users (username) where deleted_at is null;
