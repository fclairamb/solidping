-- v0.71.0 — Postgres migration.
--
-- Frozen once tagged, like every migration: a later change goes in 062.
--
--   SECTION: device-redirect   device_auth_requests.redirect_uri / code_challenge / auth_code_hash

-- ==========================================================================
-- SECTION: device-redirect (spec 2026-12-18-01)
-- ==========================================================================
-- Redirect mode of the device flow: a first-party app (the browser extension)
-- receives a one-time code on its redirect URI and exchanges it with its PKCE
-- verifier, instead of polling.
alter table device_auth_requests add column if not exists redirect_uri text;

--bun:split

alter table device_auth_requests add column if not exists code_challenge text;

--bun:split

alter table device_auth_requests add column if not exists auth_code_hash text;

--bun:split

comment on column device_auth_requests.redirect_uri is 'Redirect URI of a first-party app client receiving the one-time code. NULL for a classic (polled) request.';

--bun:split

comment on column device_auth_requests.code_challenge is 'PKCE S256 challenge the code exchange must match. NULL for a classic request.';

--bun:split

comment on column device_auth_requests.auth_code_hash is 'SHA-256 (hex) of the one-time code issued at approval of a redirect-mode request. NULL before approval and for a classic request.';
