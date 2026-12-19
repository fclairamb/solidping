-- v0.73.0 — Postgres migration.
--
-- Frozen once tagged, like every migration: a later change goes in 064.
--
--   SECTION: totp-at-rest   users.totp_secret   users.totp_recovery_codes

-- ==========================================================================
-- SECTION: totp-at-rest
-- ==========================================================================
-- 2FA material storage documentation only: no data changes. At startup the
-- server seals existing plaintext seeds with the system DEK (when a master
-- key is configured) and hashes legacy plaintext recovery codes, in place.

-- With a master key configured the column holds an encrypted envelope (JSON
-- object with the AES-256-GCM-sealed value); without one it keeps the legacy
-- base32 seed.
comment on column users.totp_secret is 'TOTP seed for 2FA: sealed envelope (JSON, encrypted with the system DEK) when a master key is configured, base32 seed otherwise. NULL if 2FA not configured.';

--bun:split

comment on column users.totp_recovery_codes is 'JSON array of password hashes (Argon2id by default) of the one-time 2FA recovery codes; the plaintext codes are shown once at confirmation and never stored.';
