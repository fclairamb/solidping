-- v0.71.0 — SQLite rollback (parity only; downs are never run in production).

-- SECTION: device-redirect
alter table device_auth_requests drop column auth_code_hash;
alter table device_auth_requests drop column code_challenge;
alter table device_auth_requests drop column redirect_uri;
