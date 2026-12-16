---
sidebar_position: 21
title: Evidence API
---

# Evidence API

*Since v0.70.*

A company that runs SOC 2 or ISO 27001 collects evidence on a schedule, with a
script or a compliance platform. The evidence API serves what the
[evidence pack](./evidence-pack.md) holds, file by file, as JSON, and a
read-only **evidence token** lets a collector read it without holding an
admin's full access.

## The evidence token

Create it under **Account > API tokens**: **New token**, type **Evidence,
read-only**. One year of validity is preselected; you can pick another or none.
**Organization > Compliance** lists the organization's evidence tokens (name,
owner, created, last used, expiry), so an admin sees which collectors exist.

With the API, it is a personal access token created with one scope:

```bash
curl -X POST https://solidping.acme.com/api/v1/orgs/acme/tokens \
  -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" \
  -d '{"name": "evidence collector", "scopes": ["evidence:read"]}'
```

What it can do:

- `GET` the routes listed below, and nothing else. Any other route, and any
  other method, answers `403 EVIDENCE_TOKEN_FORBIDDEN` ("This token can only
  read the evidence API"). It cannot read `/checks` (a check's configuration may
  hold credentials), list members, create a token, open a session, reach the
  realtime socket or the MCP endpoint, or mark an access review done.
- Only an owner or an admin of the organization can create one (`403
  FORBIDDEN` for a member). `evidence:read` cannot be combined with another
  scope (`400 VALIDATION_ERROR`).

It belongs to the member who created it and works **while that member is an
admin of the organization**. If they leave the organization or are demoted, the
token answers `403`. Create it from a shared admin account, or re-create it
when its creator leaves. Reading the API records no audit event: the token's
"last used" shows the collector's activity. Creating the token is recorded as
an `auth.token_created` event with its scopes.

## Endpoints

Every endpoint is admin-only, and also works with a dashboard session or an
admin's full-access token. `from` (included) and `to` (excluded) are RFC 3339
timestamps or plain dates read in `timezone` (default UTC), at most 366 days
apart, `to` clamped to now, as for the evidence pack; otherwise
`400 VALIDATION_ERROR`. Lists are wrapped in `data`, with the `period` and
`generatedAt`. Timestamps are RFC 3339 UTC, durations in seconds.

| Route | Content |
|---|---|
| `GET /api/v1/orgs/{org}/evidence` | Index: the organization, these resources with their URLs, the audit log retention, the server version |
| `GET /api/v1/orgs/{org}/evidence/inventory` | The rows of `inventory.csv`, plus the routing of each enabled check |
| `GET /api/v1/orgs/{org}/evidence/incidents` | The rows of `incidents.csv`, paginated, with a summary |
| `GET /api/v1/orgs/{org}/evidence/changes` | The rows of `changes.csv` |
| `GET /api/v1/orgs/{org}/evidence/availability` | The per-check and SLO tables of `availability.html` |
| `GET /api/v1/orgs/{org}/access-review` | The [access review](./access-review.md): members, roles, sign-in methods, 2FA, tokens, last review |
| `GET /api/v1/orgs/{org}/events` and `/events/export` | The [audit log](./audit-log.md), cursor-paginated, and its CSV or NDJSON export |
| `GET /api/v1/orgs/{org}/monitoring-coverage` | The [monitoring coverage](./monitoring-coverage.md) report |
| `GET /api/v1/orgs/{org}/evidence-pack` | The [evidence pack](./evidence-pack.md) zip |

The rows of `/inventory`, `/incidents` and `/changes` are built by the same code
as the CSV files of the pack, so the two always agree. Post-mortems are not
served here (they are free text; the zip has them).

### Index

```bash
curl -H "Authorization: Bearer $EVIDENCE_TOKEN" https://solidping.acme.com/api/v1/orgs/acme/evidence
```

`organization` (`uid`, `slug`, `name`), `resources` (`name`, `url`,
`description`), `auditRetention` (`days`, `source`, `keptForever`, `horizon`),
`solidpingVersion`, `generatedAt`.

### Inventory

```bash
curl -H "Authorization: Bearer $EVIDENCE_TOKEN" https://solidping.acme.com/api/v1/orgs/acme/evidence/inventory
```

A snapshot of every check: `uid`, `name`, `type`, `target`, `intervalSeconds`,
`regions`, `labels` (`key`, `value`), `enabled`, `escalationPolicy`,
`channels`, and for an enabled check its effective `routing` (`paged`,
`channel_only` or `none`) and `policySource` (`check`, `group`, `org_default`).
The target is sanitized as in the pack: the userinfo of a URL is removed and
every query value is replaced with `REDACTED`
(`https://user:pass@acme.com/?token=abc` becomes
`https://acme.com/?token=REDACTED`). A check's configuration is never served.

### Incidents

```bash
curl -H "Authorization: Bearer $EVIDENCE_TOKEN" \
  "https://solidping.acme.com/api/v1/orgs/acme/evidence/incidents?from=2026-07-01&to=2026-10-01&limit=100"
```

The incidents overlapping the period, oldest first: `uid`, `number`,
`checkUid`, `check`, `severity`, `state`, `openedAt`, `acknowledgedAt`,
`acknowledgedBy`, `resolvedAt`, `resolvedBy`, `durationSeconds`,
`timeToAcknowledgeSeconds`, `timeToResolveSeconds`, `hasPostmortem`.
`summary` covers the whole period, whatever the page: `incidentCount`,
`acknowledgedCount`, `timeToAcknowledge` and `timeToResolve` (`medianSeconds`,
`p90Seconds`, `sampleCount`). `limit` is 100 by default, 1000 at most; pass
`pagination.cursor` as `cursor` to get the next page, absent on the last one.

### Changes

```bash
curl -H "Authorization: Bearer $EVIDENCE_TOKEN" \
  "https://solidping.acme.com/api/v1/orgs/acme/evidence/changes?from=2026-07-01&to=2026-10-01"
```

Check versions created in the period, then maintenance windows overlapping it:
`kind` (`check_version` or `maintenance_window`), `time`, `end`, `checkUid`,
`check`, `version`, `origin`, `status`, `actor`, `scope`, `title`.

### Availability

```bash
curl -H "Authorization: Bearer $EVIDENCE_TOKEN" \
  "https://solidping.acme.com/api/v1/orgs/acme/evidence/availability?from=2026-07-01&to=2026-10-01"
```

`data`, one row per check (`uid`, `name`, `hasData`, `availabilityPercent`,
`downAllPeriod`), and `slos`, one row per objective (`uid`, `name`, `hasData`,
`attainmentPercent`, `targetPercent`, `state`, `budgetRemainingSeconds`).

## Feeding a compliance platform

The platforms that accept custom evidence expect it to be **pushed** to their
API. The pattern is a scheduled job (a cron, a CI schedule) that reads these
endpoints and pushes the documents. A short sketch, to adapt to your
platform's upload API:

```bash
#!/bin/sh
# Daily: read last quarter's evidence and push it to the compliance platform.
set -eu
API=https://solidping.acme.com/api/v1/orgs/acme
AUTH="Authorization: Bearer $SOLIDPING_EVIDENCE_TOKEN"
FROM=$(date -u -d '90 days ago' +%Y-%m-%d)
TO=$(date -u +%Y-%m-%d)

curl -sf -H "$AUTH" "$API/access-review" > access-review.json
curl -sf -H "$AUTH" "$API/evidence/inventory" > inventory.json
curl -sf -H "$AUTH" "$API/evidence/changes?from=$FROM&to=$TO" > changes.json
curl -sf -H "$AUTH" "$API/evidence/availability?from=$FROM&to=$TO" > availability.json
curl -sf -H "$AUTH" "$API/evidence/incidents?from=$FROM&to=$TO&limit=1000" > incidents.json

# A one-line check before pushing: how many incidents were acknowledged.
jq '{acknowledged: .summary.acknowledgedCount, total: .summary.incidentCount}' incidents.json

# Push each file to the platform (placeholder URL and token).
for file in access-review.json inventory.json changes.json availability.json incidents.json; do
  curl -sf -X POST https://compliance.acme.example/api/evidence \
    -H "Authorization: Bearer $COMPLIANCE_PLATFORM_TOKEN" \
    -F "name=solidping-$file" -F "file=@$file"
done
```

Keep the evidence token in the job's secret store, like any other credential.

## Which endpoint answers which request

| Auditor's request | Endpoint |
|---|---|
| MFA on every account | `/access-review` (`twoFactor` of each member) |
| Incidents acknowledged and resolved in time | `/evidence/incidents` |
| Every system monitored and routed to someone | `/evidence/inventory`, `/monitoring-coverage` |
| Changes tracked | `/evidence/changes` |
| Logs kept | `/events`, and `auditRetention` in `/evidence` |

## Not included

A token owned by the organization rather than a member, connectors that push
to a given compliance platform, and webhooks that push evidence when it changes
are not available yet.
