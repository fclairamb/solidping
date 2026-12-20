-- v0.71.0 — Postgres rollback (parity only; downs are never run in production).

-- SECTION: device-redirect
alter table device_auth_requests drop column if exists auth_code_hash;
--bun:split
alter table device_auth_requests drop column if exists code_challenge;
--bun:split
alter table device_auth_requests drop column if exists redirect_uri;
