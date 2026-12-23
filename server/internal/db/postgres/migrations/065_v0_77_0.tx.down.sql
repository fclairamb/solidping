-- v0.77.0 — Postgres rollback (parity only; downs are never run in production).

-- SECTION: username-sign-in
drop index if exists users_username_idx;

--bun:split

alter table users drop column if exists username;
