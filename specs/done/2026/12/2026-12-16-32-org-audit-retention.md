---
model: fable
effort: high
---

# The audit log is gone before the auditor asks for it: retention per organization

GitHub Issue: https://github.com/fclairamb/solidping/issues/1444

Part 3 of five (see the table in `2026-12-16-30-monitoring-coverage-report.md`).
Independent of the other parts.

**Ordering with PR #1531 (audit streaming, #1431):** its part 1
(`2026-12-16-02-audit-stream-engine-and-webhook.md` §"Retention") reads the audit retention
as one server-wide number through `resolveAuditRetentionDays` to detect events deleted
before a stream delivered them. This spec makes retention depend on the organization.
Whichever of the two is implemented second must use the function of §1 below for the
stream's horizon. If the stream engine exists when this spec is implemented, change it here
and add the test of §Tests.

## Source

Issue #1444 §3: "Let an org owner raise the audit retention for their org, for example up
to 3 years, within a server maximum. The #1434 manifest should state the retention that
applied to the period."

## Problem

A SOC 2 Type II report covers 3 to 12 months of operation, and fieldwork often starts after
the window has closed. The audit log is kept 365 days by default
(`config.DefaultAuditRetentionDays`). For a window from January to December audited the
next March, the events of January and February are already deleted when the evidence pack
is generated, and nothing in the pack says so.

The only setting is server-wide: `SP_AUDIT_RETENTION_DAYS`, the `audit.retention_days`
system parameter, then the config value
(`server/internal/jobs/jobtypes/job_events_cleanup.go:104`). An organization on a shared
server cannot change it, and the sweep (`DeleteEventsBefore`, `server/internal/db/service.go:1051`)
deletes by date only, for every organization at once.

## Why a spec

A new setting with a server ceiling, a change to a daily job that deletes data, an org
setting that is owner-only, a change to the evidence pack manifest, both database engines.

## Proposal

### 1. Resolution

One function, used by everything that needs the horizon of an organization (the sweep, the
org settings API, the evidence pack, the audit stream engine of #1431 when it exists):

```go
// package audit
type Retention struct {
    Days        int    // 0 = kept for ever
    Source      string // "organization" or "server"
    DefaultDays int    // the server window (0 = for ever)
    MaxDays     int    // the highest value an organization may set
}

func EffectiveRetention(ctx context.Context, dbSvc db.Service, cfg *config.Config, orgUID string) Retention
```

- **Server window**: unchanged precedence (`SP_AUDIT_RETENTION_DAYS`, system parameter,
  config, 365). Move `resolveAuditRetentionDays` behind this package so that there is one
  implementation.
- **Server maximum**: new `audit.retention_max_days` (`SP_AUDIT_RETENTION_MAX_DAYS`, same
  three tiers), default `1095` (3 years). A maximum below the server window is read as equal
  to the window: nothing can be raised.
- **Organization value**: org parameter `audit.retention_days` (same key as the system
  parameter, the precedent being `auth.session_max_duration`, read per org in
  `resolveSessionMaxDuration`, `server/internal/handlers/auth/service.go:1510`). Honored
  only when it is above the server window and at most the maximum. Any other stored value
  (the operator lowered the maximum since) is clamped at read time, not rewritten.
- When the server window is 0 (kept for ever), the organization value has no effect and
  `Source` is `server`.

An organization can only **raise** its retention. Shortening it below the server window is
not offered here (see Open questions).

### 2. The sweep

`EventsCleanupJobRun.Run` deletes in two steps, sharing the per-run batch ceiling
(`eventsCleanupMaxBatches`):

1. For each organization with a stored `audit.retention_days` parameter (a new
   `ListOrgParametersByKey(ctx, key)`; the list is short), compute its horizon with
   `EffectiveRetention` and call a new
   `DeleteOrgEventsBefore(ctx, orgUID, before, limit)`.
2. For every other organization, the server horizon:
   `DeleteEventsBeforeExcludingOrgs(ctx, before, excludedOrgUIDs, limit)`.

Both on Postgres and SQLite, both batched like `DeleteEventsBefore` today. With no
organization override, step 2 is exactly today's query: verify the plan still uses the
`created_at` index.

Safety rule, tested: an organization whose parameter cannot be read or parsed is treated as
**excluded from deletion for this run**, with a warning. A read error must never delete
events an organization asked to keep.

### 3. Setting it

Organization settings (`GET` / `PATCH /api/v1/orgs/:org/settings`, the structs around
`server/internal/handlers/auth/service.go:4629` and `:4803`):

- Response: `auditRetentionDays` (effective), `auditRetentionSource` (`organization` or
  `server`), `auditRetentionDefaultDays`, `auditRetentionMaxDays`.
- Request: `auditRetentionDays`. `0` removes the organization value (back to the server
  window). Otherwise it must be above the server window and at most the maximum, else
  `400 VALIDATION_ERROR` naming the allowed range.
- **Owner only.** The settings route is admin-only today, checked in the handler, and no
  field of it is reserved to owners yet. A `PATCH` that carries `auditRetentionDays` from an
  admin who is not an owner gets `403 FORBIDDEN` and changes nothing, including the other
  fields of the same request. Use `Role.AtLeast(models.MemberRoleOwner)`, never an equality
  check. The org parameters API (`/orgs/:org/parameters`, admin) shares the table but only
  serves the org-managed namespace (`server/internal/handlers/orgparams/service.go:85`): add
  a test that `audit.retention_days` can be neither read nor set through it, or the gate is
  bypassed.
- Changing it records `org.audit_retention.changed` with `from_days`, `to_days`, `source`.
  Add the type to `wiki/api-specification/events-catalogue.md`, to the dash0 event labels
  (every locale) and to the "What is recorded" table of
  `web/docs/docs/features/audit-log.md`.
- Config as code: if the organization kind of the manifest carries settings, add
  `auditRetentionDays` there too. If it does not, say so in the PR and leave it.

Lowering a raised value (730 back to 400, or to the default) makes older events eligible at
the next sweep. This cannot be undone: the API accepts it, the dashboard asks for
confirmation with the date before which events will be deleted.

### 4. Dashboard

`web/dash0/src/routes/orgs/$org/organization.settings.tsx`, in the security group near the
two-factor requirement: "Audit log retention", a number input in days with presets (1 year,
2 years, 3 years, capped by the maximum), the sentence "The server keeps audit events
<default> days. You can keep yours longer, up to <max> days."

- Read-only with an explanation for an admin who is not an owner.
- When the server keeps everything for ever: no input, the sentence "Audit events are kept
  for ever on this server."
- When the maximum equals the server window: no input, the sentence "This server does not
  allow a longer retention."
- Strings in every locale of `web/dash0/src/locales`.

The Audit page shows, under its filters, "Events are kept <n> days" with a link to the
setting for owners.

### 5. Evidence pack

`manifest.json` (`server/internal/handlers/evidencepack/pack.go:263`) gets:

```json
"auditRetention": {
  "days": 730,
  "source": "organization",
  "keptForever": false,
  "horizon": "2024-12-16T09:00:00Z",
  "coversPeriod": true
}
```

`horizon` is `generatedAt - days`. `coversPeriod` is false when `period.from` is before the
horizon: part of the period's audit log has already been deleted. In that case
`README.html` says so in a visible paragraph, with the horizon date, and the dashboard shows
the same warning next to the download button before the pack is generated (the compliance
page knows the period and the retention).

The manifest states the retention at generation time. A change of retention during the
period is in `audit-log.csv` as an `org.audit_retention.changed` row. `README.html` says
where to look.

### 6. Docs

- `web/docs/docs/features/audit-log.md` § Privacy and retention: the organization setting,
  the server maximum (`SP_AUDIT_RETENTION_MAX_DAYS`), that raising does not bring deleted
  events back, and one paragraph "Preparing a SOC 2 Type II or ISO 27001 audit: raise the
  retention at the start of the observation window, not at the end."
- `web/docs/docs/configuration/data-retention.md`: the new row.
- `web/docs/docs/features/evidence-pack.md`: the `auditRetention` block of the manifest.
- French translations. `Since vX.Y` on the new sections.
- Add `SP_AUDIT_RETENTION_MAX_DAYS` to `server/internal/config/envvars.go`.

## Out of scope

- Retention of check results. Daily rows are kept 13 months and monthly rows beyond
  (`web/docs/docs/configuration/data-retention.md`), so `availability.html` of an old period
  is coarser, not empty.
- A plan limit on retention in SaaS mode (see Open questions).
- Exporting events to cold storage before deletion: the result archive and #1431 cover the
  long-term copy.
- A legal hold per organization (keep for ever): a server choice today.

## Tests

- `EffectiveRetention`: no org value; org value above the window; above the maximum
  (clamped); below the window (ignored); server window 0 (org value ignored); maximum below
  the window.
- Sweep, with an injected clock, on SQLite and Postgres: two organizations, one with 730
  days. An event 400 days old is deleted for the first and kept for the second (the first
  organization is the positive control). An event 800 days old is deleted for both.
- Sweep safety: an organization whose parameter is unreadable loses nothing in that run.
- The batch ceiling is shared between the two steps.
- API: owner sets 730; admin gets 403; 100 (below the window) and 5000 (above the maximum)
  get `VALIDATION_ERROR`; `0` removes the value; the event is recorded with both values.
- Evidence pack: `coversPeriod` true and false; the README paragraph appears only when
  false.
- If the audit stream engine of #1431 exists: a stream of an organization with 730 days
  does not report a retention gap for an event 400 days old.
- Playwright: an owner changes the retention and sees the new value on the Audit page; an
  admin sees it read-only.

## Open questions

1. **May an organization shorten its retention below the server window?** Recommended: no.
   Data minimisation is a real request, but a member with the owner role could then erase
   the trail of their own actions sooner. If it is wanted later, add a floor (90 days).
2. **Default maximum.** Recommended: 1095 days. Three years covers a 12-month window, late
   fieldwork and the previous report an auditor may ask to compare with.
3. **SaaS plans.** Recommended: no entitlement in this spec. The hosted service sets the
   maximum with the environment variable. Making retention a plan lever needs a new field in
   the entitlements payload and a change in `solidping-billing`, which rejects unknown
   fields: a separate decision.
4. **Who may change it?** Recommended: owners only, as the issue says. Admins already manage
   members and tokens; the length of the trail that records them should sit one level up.

## Resolved open questions

1. **May an organization shorten its retention below the server window?** no. Data minimisation is a real request, but a member with the owner role could then erase the trail of their own actions sooner. If it is wanted later, add a floor (90 days). (autopilot: recommended answer)
2. **Default maximum.** 1095 days. Three years covers a 12-month window, late fieldwork and the previous report an auditor may ask to compare with. (autopilot: recommended answer)
3. **SaaS plans.** no entitlement in this spec. The hosted service sets the maximum with the environment variable. Making retention a plan lever needs a new field in the entitlements payload and a change in `solidping-billing`, which rejects unknown fields: a separate decision. (autopilot: recommended answer)
4. **Who may change it?** owners only, as the issue says. Admins already manage members and tokens; the length of the trail that records them should sit one level up. (autopilot: recommended answer)

## Closing the issue

This spec does not close #1444, and neither do the five parts together: the connectors of
its §1 step 2 are not specified yet. The implementing PR body references it as
`Part of #1444`.
