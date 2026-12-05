---
model: opus
effort: medium
---

# Require a credentials master key in the production compose example

## Problem
Found by the security scan of 2026-12-05 (finding BF1). Severity: Low. Anyone who can read the database can exploit it (a leaked backup or dump, or access to the Postgres volume). No SolidPing account is needed.

- Since 550b76bd (#1245), the root `docker-compose.yml` is the documented production install. README "Run it" and `web/docs/docs/installation/docker-compose.md:71` point to it.
  - Its `solidping` service sets only `SP_DB_TYPE` and `SP_DB_URL` (`docker-compose.yml:44-46`).
  - It sets neither `SP_ENCRYPTION_MASTER_KEY` (or `_FILE`) nor `SP_AUTH_JWT_SECRET`.
- With no master key, `BuildCredentialsService` returns a disabled service, and every write path stores secrets in plaintext (`server/internal/app/server.go:478-485`). The only sign is a startup WARN. That covers:
  - check credentials;
  - integration tokens;
  - secret organization parameters;
  - the generated JWT signing key (`web/docs/docs/configuration/security.md:48`: "encrypted with a master key, in plaintext without one").
- A dump of that database therefore gives:
  - the signing key, which lets the reader forge a session for any user, super admins included;
  - every stored third-party credential.

  Credentials encryption exists to prevent exactly this. The recommended install leaves it off.
- The compose header comment (`docker-compose.yml:11-12`) says the JWT secret is "kept in the database" without saying it is in plaintext. The commit's review notes acknowledge the missing key.

The master key must stay out of the database (decision 1 of `specs/done/2026/05/2026-05-02-18-credentials-encryption.md`). So the fix is to have the operator provide it, not to have the server generate and store one.

## Proposal
1. `docker-compose.yml`: add `SP_ENCRYPTION_MASTER_KEY: ${SP_ENCRYPTION_MASTER_KEY:?set SP_ENCRYPTION_MASTER_KEY in .env (openssl rand -base64 32)}` to the `solidping` service environment. This is the same refuse-to-start pattern as `POSTGRES_PASSWORD`.
   - Rewrite the header comment (lines 1-14):
     - The setup command writes both values to `.env`.
     - Secrets, the JWT signing key included, are encrypted with that key.
     - `.env` must be backed up separately from the database: losing the key loses the stored credentials.
2. README "Run it" (`README.md:51`) and `web/docs/docs/installation/docker-compose.md:71`: append the key to `.env` in the same snippet, with `echo "SP_ENCRYPTION_MASTER_KEY=$(openssl rand -base64 32)" >> .env`. Add one sentence and a link to `configuration/security.md` about keeping it safe.
   - The hand-written examples further down that page (`:86-103`, `:181-196`) should set it too, or say why they don't.
3. Existing installs that followed the example since #1245: after an upgrade, `docker compose up` refuses to start until they add the key.
   - Once they add it, `SP_ENCRYPTION_AUTO_MIGRATE` (default true) seals the existing plaintext rows, the JWT secret included, on the next start. Signed-in users stay signed in.
   - Say this in the CHANGELOG entry.
4. Keep `docker-compose.dev.yml` as it is (dev, known credentials).

## Tests
- `.github/workflows/ci.yml:597` "Validate root compose files":
  - Regression: `POSTGRES_PASSWORD=x SP_ENCRYPTION_MASTER_KEY= docker compose config --quiet` must fail. Today it succeeds, because the file never references the key.
  - Positive control: with both variables set, `docker compose config --quiet` succeeds, and the rendered config contains `SP_ENCRYPTION_MASTER_KEY` on the `solidping` service.
  - The existing `POSTGRES_PASSWORD` check keeps passing.
- If a Go test already parses the root compose file (look for one under `server/` or `scripts/`), add the same assertion there. Otherwise the CI step is the test.

## To verify
- That `SP_ENCRYPTION_AUTO_MIGRATE` seals the stored `auth.jwt_secret` on a database that was first booted without a key. Spec `2026-11-25-04` says it does. Check it on the upgrade path the CHANGELOG entry describes.

## Open questions
- Should `.env` hold the key, or should a key file on a separate volume, via `SP_ENCRYPTION_MASTER_KEY_FILE`, keep it out of the same directory as the Postgres password? Recommended answer: `.env`. It is one step for the user, keeps the key outside the database volume and its dumps, and matches how the file already handles `POSTGRES_PASSWORD`.

## Resolved open questions
- Key location: keep the master key in `.env`, next to `POSTGRES_PASSWORD`, not in a key file on a separate volume. (autopilot: recommended answer)

## Revision (2026-12-05, Florent): generate the key, warn in the dashboard
Refusing to start was too disruptive for a Low finding: every install made from the compose file since #1245 would stop at the next upgrade. Replaced by:
- `SP_ENCRYPTION_GENERATE_KEY`: with no `SP_ENCRYPTION_MASTER_KEY`, the server creates `SP_ENCRYPTION_MASTER_KEY_FILE` with a random key (mode `0600`) when it does not exist, and logs its path. An explicit `SP_ENCRYPTION_MASTER_KEY` wins over the file.
  - It refuses to start if the file is missing but the database holds a wrapped DEK (system or org): a new key could not read those secrets, so the lost file must be restored.
  - The key stays out of the database (decision 1 above holds): it lives in the `solidping-data` volume, so a Postgres dump or backup reveals no secret.
- The compose file sets `SP_ENCRYPTION_MASTER_KEY_FILE=/data/encryption.key` and `SP_ENCRYPTION_GENERATE_KEY=true`, and passes `SP_ENCRYPTION_MASTER_KEY` from `.env` when set. `docker compose up` needs only `POSTGRES_PASSWORD` again. Existing installs get a key and their plaintext secrets encrypted at the next start, with nothing to do.
- `/auth/me` carries `credentialsEncryptionDisabled: true` for a super admin when no master key is configured, and dash0 shows a warning banner on every org page saying so, with a link to the security docs.
