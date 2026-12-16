---
model: fable
effort: high
---

# An evidence collector needs an admin's full token: a read-only evidence token and API

GitHub Issue: https://github.com/fclairamb/solidping/issues/1444

Part 4 of five (see the table in `2026-12-16-30-monitoring-coverage-report.md`).
Independent, but better after part 1: the coverage report is one of the resources the token
reads. If part 1 is not merged, leave that resource out and say so in the PR.

## Source

Issue #1444 §1, step 1: "a read-only, scoped 'evidence' API token (no write, no secrets),
documented with the endpoints an evidence collector needs: checks and their alert routing,
incidents with acknowledge/resolve times, members with role and 2FA status, audit events,
SLO attainment."

## Problem

A company that runs SOC 2 or ISO 27001 collects evidence on a schedule: a script, or a
compliance automation platform that accepts custom evidence through its API. To read
SolidPing today that collector needs a personal access token of an **admin**, because the
access review, the evidence pack and the members coverage are admin-only
(`server/internal/app/server.go:1921`). Such a token can do everything its owner can:
delete checks, change members, create other tokens. An auditor who sees a full-admin token
stored in a third-party tool writes a finding about it.

Two more problems with the existing read endpoints:

- `GET /orgs/:org/checks` returns each check's configuration, and some credential fields in
  it are sent in clear (`RedactedConfigKeys`, `server/internal/handlers/checks/service.go:1035`).
  It is not an endpoint for a token that must hold no secret.
- The evidence pack is a zip of CSV and HTML for a human. A collector wants JSON per
  resource.

What exists to build on:

- A PAT can carry scopes (`CreateTokenRequest.Scopes`, stored in the token's properties,
  `server/internal/handlers/auth/service.go:2183`). Only `mcp` and `mcp:read` have a
  meaning. Any scoped PAT is treated as an MCP credential and refused on REST except on an
  allowlist of route patterns (`IsMCPCredential`, `IsMCPCredentialRouteAllowed`,
  `server/internal/handlers/auth/mcp_credential_guard.go`).
- The scopes of a PAT are not validated at creation: any string is stored.
- The evidence pack builders already produce the rows, with the redaction rules written
  down (`server/internal/handlers/evidencepack`, `web/docs/docs/features/evidence-pack.md`).

## Why a spec

A new kind of credential on the central auth path, deny by default, plus new endpoints whose
content must stay identical to the evidence pack.

## Proposal

### 1. The scope

A new PAT scope, `evidence:read`.

- **Creation**: `POST /api/v1/orgs/:org/tokens` with `scopes: ["evidence:read"]`. Only an
  org admin or owner may create one (a member or viewer gets `403 FORBIDDEN`). It cannot be
  combined with another scope (`400 VALIDATION_ERROR`).
- **Validate scopes at creation for every PAT**: accept `mcp`, `mcp:read`,
  `evidence:read`, refuse anything else with `VALIDATION_ERROR`. Tokens already stored with
  an unknown scope keep being refused everywhere, as today.
- A PAT inherits its owner's role when it is validated. Every evidence route is admin-only,
  so **an evidence token works while its creator is an admin of the organization**. If they
  leave or are demoted it answers 403. State this in the dashboard and the docs (see Open
  questions for a token that belongs to the organization).
- Creation is already an audit event: add the scopes to its payload if they are not there.
- The token cannot mint another token, open a session or reach the realtime socket: the
  existing PAT and scoped-credential refusals apply. Check each place that refuses an MCP
  credential today (`RequireAuth`, the realtime WS handshake, feedback attribution, the
  OAuth consent endpoint) and make it refuse an evidence token too.

### 2. The guard

In `server/internal/handlers/auth`, next to `mcp_credential_guard.go`:

- `Claims.IsEvidenceCredential()`: a PAT whose scopes are exactly `["evidence:read"]`.
- `Claims.IsMCPCredential()` no longer returns true for it. Keep its behaviour for every
  other scoped credential, including one with an unknown scope.
- `IsEvidenceRouteAllowed(method, routePattern)`: an **allowlist** of `GET` routes, by
  resolved route pattern (`httpx.RoutePattern`), like the demo and MCP guards.
- In `RequireAuth` (`server/internal/middleware/auth.go:136`), at the same choke point: an
  evidence credential on a route outside the list gets `403` with a new code
  `EVIDENCE_TOKEN_FORBIDDEN` and the message "This token can only read the evidence API".
  403 and not the 401 of the MCP guard: the token is valid, the route is not for it.
- The MCP endpoint refuses it (`hasMCPAccess` already answers false for a scope list without
  `mcp`): keep it so, with a test.

The allowlist:

| Route | Content |
|---|---|
| `GET /api/v1/orgs/:org/evidence` | Index: organization, the resources below with their URLs, the audit retention (part 3, when present), the server version |
| `GET /api/v1/orgs/:org/evidence/inventory` | New, §3 |
| `GET /api/v1/orgs/:org/evidence/incidents` | New, §3 |
| `GET /api/v1/orgs/:org/evidence/changes` | New, §3 |
| `GET /api/v1/orgs/:org/evidence/availability` | New, §3 |
| `GET /api/v1/orgs/:org/access-review` | Existing: members, role, sign-in methods, 2FA, tokens, last review |
| `GET /api/v1/orgs/:org/events` and `/events/export` | Existing: the audit log, cursor-paginated, and its CSV / NDJSON export |
| `GET /api/v1/orgs/:org/monitoring-coverage` | Part 1 |
| `GET /api/v1/orgs/:org/evidence-pack` | Existing: the zip |

Nothing else: not `/checks`, not `/members`, not `/auth/me`, no `POST` (so not
`/access-review/complete`).

### 3. The evidence API

"The evidence pack, file by file, as JSON." Four new endpoints under
`/api/v1/orgs/:org/evidence`, admin-only (same chain as `/access-review`), usable with a
session, a normal admin PAT or an evidence token:

| Endpoint | Same rows as | Period |
|---|---|---|
| `/inventory` | `inventory.csv` | none (snapshot) |
| `/incidents` | `incidents.csv`, plus a `summary` (count, median and p90 time to acknowledge and to resolve, as in `incidents.html`) | `from`, `to` |
| `/changes` | `changes.csv` | `from`, `to` |
| `/availability` | the per-check table and the SLO table of `availability.html` | `from`, `to` |

- `from`, `to`, `timezone` parsed by `evidencepack.ParseParams`, same limits.
- Lists are wrapped: `{ "data": [...], "period": {...}, "generatedAt": "..." }`. camelCase
  keys. Timestamps RFC 3339 UTC, durations in seconds.
- **One builder, two writers.** Refactor the pack so that each of these files is built as
  typed rows, then written as CSV (pack) or JSON (API). A test compares, for the same
  fixture and clock, the CSV rows with the JSON rows field by field: they cannot drift.
- Same redaction as the pack: `/inventory` carries the sanitized **target**, never a
  check's configuration (`targetOf`, `sanitize.go`). Post-mortems are not served here (they
  are free text; the zip has them).
- When part 1 is merged, `/inventory` also carries the effective routing of each check
  (`routing`, `policySource`), from the coverage computation.
- `/incidents` is paginated with `limit` and `cursor` (an incident-heavy year can be large).
  The other three are bounded by the number of checks and are returned whole.
- Reading these endpoints records no audit event. The token's `lastActiveAt` shows use.
  Generating the zip keeps recording `org.evidence_pack.generated`.
- OpenAPI entries for the five new routes (index included), `make generate`. The SDK
  repositories pick them up at their next SolidPing bump.

### 4. Dashboard

- Where personal access tokens are created: a token type choice, "Full access (your role)"
  or "Evidence, read-only", the second only offered to admins and owners. For the evidence
  type, a sentence: "Reads the evidence API of this organization and nothing else. It works
  while you are an admin of this organization." The scope is shown in the token list.
- **Organization > Compliance**: a short card "Collect evidence automatically" that explains
  the evidence token in two sentences, links to the token page and to the docs, and lists
  the organization's evidence tokens (name, owner, created, last used, expiry) so an admin
  sees which collectors exist. This needs an admin-only list of the organization's evidence
  tokens: add `GET /api/v1/orgs/:org/evidence/tokens` (metadata only, never a value; not on
  the evidence token's own allowlist).
- The access review already counts each member's active tokens. Leave the count as is.
- Strings in every locale of `web/dash0/src/locales`.

### 5. Docs

New page `web/docs/docs/features/evidence-api.md` (`Since vX.Y`):

- What the token can and cannot do, and that it stops working when its creator is no longer
  an admin.
- Each endpoint with one `curl` example and its fields.
- "Feeding a compliance platform": the platforms that accept custom evidence expect it to be
  **pushed** to their API, so the pattern is a scheduled job that reads these endpoints and
  pushes the documents. Give a short, generic script (shell with `curl` and `jq`), with
  `acme` placeholders. Name no vendor.
- Which endpoint answers which usual request: MFA on every account (`/access-review`),
  incidents acknowledged and resolved in time (`/evidence/incidents`), every system
  monitored and routed (`/evidence/inventory`, `/monitoring-coverage`), changes tracked
  (`/evidence/changes`), logs kept (`/events`).

Link it from `features/evidence-pack.md`, `features/audit-log.md` and
`features/access-review.md`. French translation.

## Out of scope

- Native connectors that push to a given compliance platform, and any marketplace listing:
  issue #1444 §1 step 2, a later decision.
- Scopes for anything else (a general read-only token, per-resource scopes).
- A token owned by the organization rather than by a member (see Open questions).
- Webhooks that push evidence when it changes.

## Tests

- Guard, table-driven over the whole route table (the route enumeration used by the OpenAPI
  coverage test of PR #1534 or by `MCPCredentialAllowedRoutes`' test): an evidence token is
  refused with `EVIDENCE_TOKEN_FORBIDDEN` on **every** route that is not on the allowlist,
  and on every non-`GET` method of the routes that are. Positive control: it gets 200 on
  each allowlisted route.
- Every allowlist entry names a route that exists (same test shape as the MCP allowlist).
- The token of an admin who is then demoted to member gets 403 on the allowlisted routes.
- Creation: a member cannot create one; `["evidence:read", "mcp"]` and `["nope"]` are
  `VALIDATION_ERROR`; a plain PAT and an `mcp:read` PAT behave as before.
- MCP: an evidence token is refused by the MCP endpoint; an `mcp:read` PAT is still refused
  on the evidence routes.
- No secret: a check whose target is `https://user:pass@acme.com/?token=abc` appears in
  `/inventory` without the userinfo and with the query value replaced, and no response of
  any evidence route contains the check's configuration.
- CSV and JSON agree (§3).
- Realtime socket, feedback attribution and OAuth consent refuse the token.
- Playwright: an admin creates an evidence token, sees it on the Compliance card; a member
  is not offered the type.

## Open questions

1. **Dedicated JSON endpoints, or allowlist the existing ones?** Recommended: dedicated, as
   described. `GET /checks` returns configuration with some credentials in clear, so it
   cannot be on the list, and one redaction rule shared with the pack is easier to defend to
   an auditor than a list of exceptions.
2. **A token that belongs to the organization.** Recommended: not now. Today every token
   belongs to a member, and the access review is built on that. A collector that must
   survive its creator leaving is a real need: revisit with "service accounts" as its own
   feature, and until then document "create it from a shared admin account or re-create it
   when the admin leaves".
3. **Mandatory expiry.** Recommended: optional, with one year preselected in the dashboard.
   A forced short expiry breaks a collector in the middle of an observation window, which is
   the worse failure for this use.
4. **Should each read be an audit event?** Recommended: no. A collector polling hourly would
   bury the trail. `lastActiveAt` and the generation event of the zip are enough.

## Resolved open questions

1. **Dedicated JSON endpoints, or allowlist the existing ones?** dedicated, as described. `GET /checks` returns configuration with some credentials in clear, so it cannot be on the list, and one redaction rule shared with the pack is easier to defend to an auditor than a list of exceptions. (autopilot: recommended answer)
2. **A token that belongs to the organization.** not now. Today every token belongs to a member, and the access review is built on that. A collector that must survive its creator leaving is a real need: revisit with "service accounts" as its own feature, and until then document "create it from a shared admin account or re-create it when the admin leaves". (autopilot: recommended answer)
3. **Mandatory expiry.** optional, with one year preselected in the dashboard. A forced short expiry breaks a collector in the middle of an observation window, which is the worse failure for this use. (autopilot: recommended answer)
4. **Should each read be an audit event?** no. A collector polling hourly would bury the trail. `lastActiveAt` and the generation event of the zip are enough. (autopilot: recommended answer)

## Closing the issue

This spec does not close #1444, and neither do the five parts together: the connectors of
its §1 step 2 are not specified yet. The implementing PR body references it as
`Part of #1444`.
