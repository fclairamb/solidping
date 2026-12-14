---
sidebar_position: 18
title: Audit log
---

# Audit log

SolidPing records who did what, when, and from where — sign-ins, membership
changes, API tokens, and every configuration change — in one org-scoped,
append-only trail. It is the answer to the questions an ISO 27001 or SOC 2
reviewer asks, and to the more urgent ones you ask at 3am ("who changed this
escalation policy?").

Find it in the dashboard under **Organization → Audit**. It is visible to org
**admins and owners** only.

## What is recorded

| Category | Events |
|---|---|
| Authentication | sign-in succeeded / failed, sign-out |
| Credentials | API token, agent enrollment key, and OAuth/MCP grant created / revoked |
| Membership | invited, joined, removed, role changed |
| Integrations | created, updated, deleted |
| Escalation policies | created, updated, deleted |
| On-call schedules | created, updated, deleted; overrides added / removed (as an update of the schedule) |
| Status pages | created, updated, deleted |
| Maintenance windows | created, updated, deleted |
| Config as code | apply, with created/updated/deleted counts |
| Organization | settings updated; audit log exported (`org.audit_log.exported`) |
| Private-location agents | connected, disconnected (with the reason: ping timeout, revoked, server shutdown, error) |
| Checks & incidents | the pre-existing check and incident lifecycle events, and history resets (`check.history_reset`, with the requested and effective dates) |

Each entry carries the acting user (or "system" / an API token), the time, the
object acted on, and — unless you turn it off — the client IP address and user
agent.

Events are recorded by the service that performs the change, not by a request
log sitting in front of it. That means a change made through the API, the CLI,
the MCP server or a config-as-code apply is recorded identically, and each
entry says what actually changed rather than which URL was called.

## What is never recorded

The audit log is readable by every org admin, so it is designed on the
assumption that whatever it stores is disclosed to all of them:

- **No secrets.** Passwords, password hashes, API token values, bot tokens,
  webhook URLs, signing secrets and provider credentials are stripped before an
  entry is written.
- **No config payloads.** A config-as-code apply records the manifest name and
  how many checks were created, updated and deleted — never the manifest, which
  routinely carries secret references.
- **Changed field names, not always values.** An update entry lists the fields
  that moved, and shows before → after only for non-sensitive scalar values.
  Rotating a webhook secret shows up as "the secret changed", and nothing more.

Two more absences are worth knowing about, because they are things you might
reasonably go looking for:

- **Token refreshes are not entries.** When an app connected through OAuth (for
  example an MCP client) trades its refresh token for a new one — which it does
  automatically, over and over, for as long as the connection lasts — nothing
  is written. You get one entry when the app was **granted** access and one
  when that access was **revoked**; the routine renewals in between would run
  to thousands of entries a month and tell you nothing the grant did not
  already say.
- **Revoking a token that was already gone is not an entry.** Asking to revoke
  an unknown or already-revoked token succeeds quietly, by design — the
  endpoint answers the same way either way so that nobody can use it to test
  whether a stolen token is still live. Writing an entry for it would give away
  exactly what that silence protects. A revocation you actually see in the log
  is one that really happened.

  A **mismatched** revoke is different and **is** recorded: if an app presents
  a token that belongs to a different app, that is a security signal, and it
  appears as a "token misuse" entry naming both apps.

## Failed sign-ins

Failed sign-ins are the one event a stranger can trigger at will, so they get
special handling — otherwise a credential-stuffing run would bury your real
audit trail under its own noise:

- Repeated failures for the same account from the same address, within a short
  window, collapse into **one entry with a counter** ("47 attempts between
  09:02 and 09:11"), which is also easier to read than 47 rows.
- An hourly per-organization ceiling caps how many failed-sign-in entries can
  be created. The counter lives in each server process's memory, so a
  multi-replica deployment enforces the ceiling **per replica** — still a hard
  bound, just N times the configured one.

A sign-in attempt that cannot be matched to an organization is not recorded —
there is no shared bucket a stranger can write into.

## Privacy and retention

| Setting | Environment variable | Default |
|---|---|---|
| Capture client IP addresses | `SP_AUDIT_CAPTURE_IP` | `true` |
| Retention window, in days | `SP_AUDIT_RETENTION_DAYS` | `365` |
| Failed sign-in fold window, in minutes | `SP_AUDIT_FAILED_LOGIN_FOLD_WINDOW_MINUTES` | `10` |
| Failed sign-ins recorded per org per hour | `SP_AUDIT_FAILED_LOGIN_MAX_PER_ORG_PER_HOUR` | `60` |

Set `SP_AUDIT_CAPTURE_IP=false` and no IP address is **stored** at all — not
merely hidden from the UI. This is the switch for deployments where client
addresses are personal data you would rather not hold.

A daily cleanup job removes entries older than the retention window. Setting
`SP_AUDIT_RETENTION_DAYS=0` (or any negative value) keeps everything forever,
which is what you want under a legal hold. The same works for the global
`audit.retention_days` system parameter. A value that is not an integer is
ignored with a warning.

## Reading it through the API

The audit log is the organization events endpoint:

```bash
curl -H "Authorization: Bearer $TOKEN" \
  'https://solidping.io/api/v1/orgs/acme/events?type=auth,member&since=2026-08-01T00:00:00Z&limit=100'
```

- `type` filters by category (`auth`, `member`, `integration`, …)
- `eventType` filters by exact type (`member.role_changed`)
- `actorUserUid` filters to one person's actions
- `targetType` filters to a kind of object; `targetUid` to one exact object;
  `target` is free text (a UID, or part of the object's name)
- `sourceIp` filters to one client address (admins and owners only)
- `since` / `until` bound the window (RFC3339)
- `cursor` pages through the result; hand `pagination.cursor` back verbatim

Authentication events, IP addresses and user agents are returned to org admins
and owners only — the same rule the dashboard follows, enforced server-side.

## Exporting for an audit

Auditors usually want a file, not an API. On **Organization → Audit**, the
**Export** button downloads what the current filters show as a CSV or an NDJSON
file. The period is the one selected on the page ("All time" exports the last 366
days).

The same export is available over the API, streamed so a full year never sits in
memory, oldest first:

```bash
curl -H "Authorization: Bearer $TOKEN" -o audit.csv \
  'https://solidping.io/api/v1/orgs/acme/events/export?format=csv&since=2026-01-01T00:00:00Z&until=2026-12-31T23:59:59Z'
```

- `format=csv` or `format=ndjson` (or an `Accept: text/csv` /
  `application/x-ndjson` header); the filters are those of the event list
- `since` is required, `until` defaults to now, and the window cannot exceed 366
  days: export a longer period as several files
- CSV columns: `time` (UTC, RFC 3339), `event_type`, `category`, `actor_type`,
  `actor_uid`, `actor_name`, `actor_email`, `target_type`, `target_uid`,
  `target_name`, `changed_fields`, `source_ip`, `user_agent`, `event_uid`,
  `incident_uid`, `check_uid`, `payload`. Cells a spreadsheet would read as a
  formula get a leading `'`.
- NDJSON: one event per line, in the shape of the event list plus `category`
- `payload` carries the before and after values only where the log already
  records them; redaction is unchanged

The export follows the same visibility rules as the API: members who are not
admins or owners get no authentication events, IP addresses or user agents.

Every export is itself recorded as an `org.audit_log.exported` event, with who
exported which period and filters.

The audit log is also one of the files of the [evidence pack](./evidence-pack.md).

Streaming export to a SIEM (webhook or syslog) is not available yet.
