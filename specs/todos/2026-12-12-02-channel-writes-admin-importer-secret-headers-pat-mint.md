---
model: opus
effort: high
pr: own
---

# Notification channel writes need admin, importers keep credential headers secret, a PAT cannot outlive its parent

## Problem

From security advisory GHSA-jccr-gw48-wq9m.

Severity: Medium overall (three independent gaps, each Low to Medium). Reported against v0.66.0; all three are still present on main at cd4e1e5c4.

### 1. A `user` member can rewrite, disable or delete notification channels (Medium)

- Who can trigger it: any org member with the `user` role, or a personal access token (PAT) of such a member.
- Routes: `server/internal/app/server.go:2096-2111` registers `POST`, `PATCH /:uid`, `DELETE /:uid`, `POST /:uid/rotate-secret` on `/orgs/:org/integrations` (and the `/channels` alias) through `orgGroup`, whose only floor is `RequireOrgWrite` (the `user` role, `server.go:1000-1006`).
- Handlers: `server/internal/handlers/integrations/handler.go:36-60` (`requireAdminForSourceType`) gates only data-source types (`CanSource`). Its comment says notification channels are self-service on purpose. `CreateIntegration` (`:105`), `UpdateIntegration` (`:174`) and `DeleteIntegration` (`:206`) therefore let a `user` write any notification channel of the org.
- Impact: the member can point an existing channel (Telegram bot token + chat id, webhook URL, Slack, email...) at a destination they control and receive every future alert of the org, or disable or delete alerting so an outage goes unnoticed. Private settings stay masked on read, but the write replaces them. The audit log records `integration.updated`, which is detection, not prevention.
- This is the same class as the published GHSA-f2m3-h32r-f999 (member-writable Slack `team_id`), for every other channel type.
- Other write paths for the same objects:
  - MCP `create_integration` is a `writeTool()` (`server/internal/mcp/access.go:99`), so a `user` can create channels over MCP too.
  - Manifest apply (`POST /orgs/:org/apply`, which reconciles channels) is already admin-only (`server.go:1302-1307`).
  - The per-check channel links (`/orgs/:org/checks/:check/integrations`, `server.go:1435-1441`) only attach existing channels to checks the member can already edit. They stay out of scope.

### 2. Every importer copies credential headers into the plain check config (Medium)

- Who can trigger it: an org admin runs an import (`orgChecksAdmin` `/import` routes and `sp checks import`, e.g. `--from uptime-kuma-db`). Every org member, `viewer` included, can then read the copied secrets with `GET /orgs/:org/checks/:uid`.
- Where: `server/internal/handlers/checks/importers/uptimekuma.go:330-331` (`kumaHeaders`, `:368`), `betterstack.go:563`, `gatus.go:383`, `pingdom.go:614`. Each one writes the source headers, `Authorization`, `Cookie`, `X-Api-Key` included, to `cfg["headers"]`.
- The HTTP checker already has an encrypted `secretHeaders` map (`server/internal/checkers/checkhttp/config/config.go:25`, `:124`), exposed only as `configPrivateKeys`.
- The importers already have a policy for this: Kuma basic-auth credentials are deliberately not imported (`uptimekuma.go:270-276`, "SolidPing never re-persists secrets from a foreign export"). Headers bypass that policy.
- Correction to the advisory: the flaw is not specific to the Uptime Kuma importer. All four importers that map headers have it.

### 3. A PAT can mint a PAT that outlives it (Low)

- Who can trigger it: the holder of an unscoped PAT, for example a leaked one.
- `POST /orgs/:org/tokens` (`server.go:1047-1049`) is on `orgGroupSelf` and is not in `patForbiddenRoutes` (`server/internal/handlers/auth/pat_guard.go:36-38` says minting a PAT in its own org is deliberately kept).
- `CreatePAT` (`server/internal/handlers/auth/service.go:2119`) takes `req.ExpiresAt` as is, `nil` (never expires) included, and records no link to the PAT that made the request.
- So a PAT that expires tomorrow, or that the owner is about to revoke, can mint a non-expiring replacement. Revoking or letting the original expire leaves the replacement working.
- Scoped PATs and OAuth tokens (MCP credentials) cannot reach the route (`mcp_credential_guard.go`, allowlist), so this is not a scope escalation. It only extends the token's lifetime.
- The advisory's side note about `POST /auth/logout` with a PAT returning 200 is expected behaviour, not a flaw. Out of scope.

## Proposal

1. Channel writes become admin-only.
   - In `server/internal/app/server.go:2096-2111`, register `POST ""`, `PATCH /:uid`, `DELETE /:uid` and `POST /:uid/rotate-secret` on an admin chain (`RequireAuth`, `RequireOrgAccess`, `RequireOrgAdmin`, like `orgIntegrationIdentitiesAdmin` at `:2122-2127`). Keep `GET ""`, `GET /:uid` and `POST /:uid/test` on `orgGroup`, so a `user` can still read masked channels and send a test notification.
   - Apply the same gate to the Freebox pairing and A2A resolve-card routes only if they create or change an integration row (see To verify).
   - `requireAdminForSourceType` then has nothing left to gate on these routes. Remove it, or keep it as defence in depth with an updated comment.
   - MCP: change `toolCreateIntegration` to an admin-level access in `server/internal/mcp/access.go:99`, using whatever the existing admin tools use.
   - dash0: hide or disable the create / edit / delete controls of the integrations pages for non-admins, and show "Permission Denied" on a 403 (AGENTS.md frontend rule). Update the docs page that describes roles, and add a CHANGELOG entry (this changes behaviour for `user` members).
2. Importers keep credential headers secret.
   - Add one shared helper in `server/internal/handlers/checks/importers/` that splits a header map: a header whose name (case-insensitive) is `Authorization`, `Proxy-Authorization`, `Cookie`, or matches `api-key` / `apikey` / `token` / `secret` / `password` (with `-`, `_` or nothing in between) goes to `cfg["secretHeaders"]`. Everything else stays in `cfg["headers"]`.
   - Call it from `uptimekuma.go`, `betterstack.go`, `gatus.go` and `pingdom.go` in place of the direct `cfg["headers"] = headers`.
   - Add one import warning per moved header ("header X was stored as a secret header"), so the operator sees it.
   - Check that the apply path encrypts `secretHeaders` coming from an import document exactly as it does for a hand-written one (see To verify).
3. A PAT cannot extend its own lifetime.
   - In `CreatePAT`, when the caller authenticated with a PAT (`claims.IsPAT()` / `IsPATCredential(ctx)`), refuse a request with no `expiresAt`, and refuse an `expiresAt` later than the calling PAT's own expiry. Return 403 `PAT_FORBIDDEN` with a message saying to sign in to mint a longer-lived token. A non-expiring calling PAT keeps today's behaviour.
   - Alternative, if the Open question is answered the other way: add `{POST, ImpersonationPatternOrgTokens}` to `patForbiddenRoutes` (`pat_guard.go`) and update its comment and route-table test.

## Tests

- `server/internal/handlers/integrations` (or the app route test that covers role floors):
  - A `user` gets 403 on `POST /orgs/:org/integrations`, `PATCH /:uid` (settings and `enabled`), `DELETE /:uid` and `POST /:uid/rotate-secret`, on both the `/integrations` and the `/channels` prefix. This test fails before the fix.
  - Positive control: an `admin` gets 2xx on the same four calls, and a `user` still gets 200 on `GET` (with private settings masked) and on `POST /:uid/test`.
  - A `viewer` keeps getting 403 on every write.
- `server/internal/mcp`: `create_integration` is refused for a `user` token and accepted for an `admin` token.
- `server/internal/handlers/checks/importers`: for each of the four importers, a source monitor with `Authorization: Bearer x` and `Accept: application/json` produces `secretHeaders` with `Authorization` and plain `headers` with only `Accept`, plus one warning. The test fails before the fix. Positive control: a monitor with only non-credential headers produces no `secretHeaders` and no warning.
- `server/internal/handlers/auth`:
  - A PAT that expires in 1 day gets 403 when it asks for a PAT with no expiry or one that expires in 30 days. This test fails before the fix.
  - Positive control: the same PAT can mint one that expires in 1 hour, and a dashboard session can still mint a non-expiring PAT.
- dash0 Playwright: a `user` sees the integrations list but no create / edit / delete controls. An `admin` sees them.

## To verify

- Whether `POST /orgs/:org/integrations/freebox/pair` and `POST /orgs/:org/integrations/a2a/resolve-card` create or change an integration row. Gate them with the others only if they do.
- Whether any dash0 flow run by `user` members (onboarding, the Slack install, the check form's "create a channel" shortcut) calls the integration write routes, and would break under the new gate.
- That `ApplyChecks` seals `secretHeaders` from an import document like a hand-written manifest, and never echoes them back in the import response.

## Open questions

- Should a `user` keep any channel write right, such as creating a new channel without being able to edit or delete existing ones? Recommended: no. A new channel can also be attached to checks to exfiltrate alert content, and admins are the people who own alert destinations.
- For the PAT gap: cap the child's lifetime at the parent's (recommended, it keeps CI rotation working), or forbid minting a PAT with a PAT outright (simpler, but breaks automation that rotates its own token)?

## Resolved open questions

- A `user` keeps no channel write right: create, update, delete and rotate-secret are admin-only; `user` keeps read access and the test button. (autopilot: recommended answer)
- PAT minted by a PAT: cap the child's expiry at the parent's (a child without expiry, or with a later one, gets the parent's expiry or is refused); minting with a PAT stays allowed so CI rotation keeps working. (autopilot: recommended answer)
