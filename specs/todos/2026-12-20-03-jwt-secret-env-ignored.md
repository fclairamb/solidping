# Ignore SP_AUTH_JWT_SECRET after the JWT key ring deprecation

## Context

v0.73.0 (spec `2026-12-20-02-jwt-key-ring`) moved JWT signing to a rotating key ring in the database and deprecated `SP_AUTH_JWT_SECRET` (and `auth.jwt_secret`): the value is imported once as a legacy key (source `imported_env`), kept for 365 days of verification only.

## Proposal

Three minor releases later, in **v0.76.0**:

- the server no longer reads `SP_AUTH_JWT_SECRET` / `auth.jwt_secret` at all (no legacy import, `AuthConfig.JWTSecret` removed from the config and from the `internal/jwtring` allowed readers);
- at startup, when the variable is set, log a warning naming it (`SP_AUTH_JWT_SECRET is ignored since v0.76.0, remove it`);
- the Helm chart no longer passes it, the docs drop the deprecation block and say "Removed in v0.76.0".

Instances that never booted a v0.73.0 to v0.75.x release lose their legacy sessions and links on upgrade: say so in the release notes.

## Tests

- Config test: the variable set yields a warning and no legacy source.
- Upgrade test: legacy tokens signed before the ring are rejected after the removal.
