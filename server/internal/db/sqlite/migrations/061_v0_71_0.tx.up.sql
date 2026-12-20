-- v0.71.0 — SQLite migration.
--
-- Frozen once tagged, like every migration: a later change goes in 062.
--
--   SECTION: device-redirect   device_auth_requests.redirect_uri / code_challenge / auth_code_hash

-- ==========================================================================
-- SECTION: device-redirect (spec 2026-12-18-01)
-- ==========================================================================
-- device_auth_requests.redirect_uri: redirect URI of a first-party app client receiving the one-time code, NULL for a classic (polled) request
alter table device_auth_requests add column redirect_uri text;
-- device_auth_requests.code_challenge: PKCE S256 challenge the code exchange must match, NULL for a classic request
alter table device_auth_requests add column code_challenge text;
-- device_auth_requests.auth_code_hash: SHA-256 (hex) of the one-time code issued at approval, NULL before approval and for a classic request
alter table device_auth_requests add column auth_code_hash text;
