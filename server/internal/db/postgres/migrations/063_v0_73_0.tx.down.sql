-- v0.73.0 — Postgres rollback (parity only; downs are never run in production).

-- SECTION: totp-at-rest
comment on column users.totp_secret is 'Base32-encoded TOTP secret for 2FA. NULL if 2FA not configured.';

--bun:split

comment on column users.totp_recovery_codes is 'JSON array of hashed one-time recovery codes for 2FA bypass.';
