---
model: sonnet
effort: high
---

# Dashboard availability (strips and percentages) still counts planned maintenance as downtime

GitHub Issue: https://github.com/fclairamb/solidping/issues/1330

## Source

Follow-up to #1315 / #1317 (status page `settings.availability.excludeMaintenance`). A user
tested the #1317 build: the public status page is now right during an active maintenance
window, but the **main dash0 dashboard** still paints the maintenance period red in the
availability bars and lowers its percentage (his screenshots: the whole red stretch is an
active maintenance window). Expected: the dashboard applies the same exclusion as the status
page, or an explicit equivalent setting.

The report is right, and it is not a regression: spec
`specs/done/2026/12/2026-12-08-06-status-page-exclude-maintenance.md` deliberately left them
out ("Badges, the uptime report and the dash0 availability strips keep counting maintenance.
Converging them is a separate change."). This spec is that change.

## Problem

The data is already there: every result recorded in an active window is tagged
(`results.maintenance`, rolled up as `maintenance_checks` / `maintenance_successful_checks`),
and the shared engine carries it as `uptimebar.BucketStats.MaintTotal` / `MaintUp`
(`server/internal/uptimebar/bucketing.go:71-81`). Only the SLO path and the status page
subtract it (`BucketStats.ExcludingMaintenance()`, `bucketing.go:137`;
`uptimebar.ClassifyStatsExcludingMaintenance`, `classify.go:112`). The dashboard surfaces all
read raw counts:

1. **Glance strips** (the per-check bars on the dashboard): `GET /orgs/:org/availability/buckets`
   → `GetOrgAvailabilityBuckets` (`server/internal/handlers/availability/org_buckets.go:52`)
   → `bucketDTO` (`server/internal/handlers/availability/buckets.go:209`), which classifies with
   plain `uptimebar.ClassifyStats` (`buckets.go:217`) and reports `stats.Total` / `stats.Up`.
   The doc comment at `buckets.go:241-245` states the exclusion is "deliberately SLO-only
   today".
2. **Availability tiles** (24h / 7d / 30d percentages, `GET /orgs/:org/checks/stats?with=availability`):
   `availabilityStats` (`server/internal/handlers/checks/stats.go:291`) →
   `db.GetOrgAvailability` (`server/internal/db/sqlite/sqlite.go:7305`,
   `server/internal/db/postgres/postgres.go:7346`), which sums `successful_checks` /
   `total_checks` on rollups and counts raw rows by status, ignoring the maintenance columns.
3. **Same engine, check page** (consistency with the dashboard; `buckets.go:241-245` argues the
   strip must not disagree with the table next to it): `GetAvailabilityBuckets` (strip under
   the response-time chart, `buckets.go:246`) and `GetAvailability` (availability table,
   `server/internal/handlers/availability/service.go:143`).
4. **Front**: `web/dash0/src/components/ui/uptime-strip.tsx:74` and
   `web/dash0/src/components/ui/availability-strip.tsx` classify through
   `web/dash0/src/lib/availability-status.ts`, which has no `maintenance` status (status0's twin
   gained one in #1317: `web/status0/src/lib/availability-status.ts`).

## Why a spec

- A changed API: the bucket DTO gains a `maintenance` status (and likely maintenance counters),
  the stats endpoint changes semantics; OpenAPI and docs follow.
- A product decision the reporter did not settle: always exclude, or a setting, and at which
  scope (see open questions).
- Over ~4 files / ~150 lines: two DB dialects, three handlers, two dash0 strips, the classifier
  twin, locales, docs.

## Proposal

1. **Setting** (per the answer to Q1): an org parameter `availability.exclude_maintenance`,
   default on (nil = true), mirroring the status page default. Exposed in the org settings
   (dash0), five locales.
2. **Buckets** (`buckets.go`, `org_buckets.go`): when the setting is on, `bucketDTO` uses
   `uptimebar.ClassifyStatsExcludingMaintenance` and reports the effective counts / percentage;
   the cell carries `maintenanceChecks` / `maintenanceFailures` like the status page chart
   points, and status `maintenance` for a cell measured only during maintenance, or that failed
   only during it. The `window` fold follows the same rule. Update the comment at
   `buckets.go:241`.
3. **Stats tiles** (`GetOrgAvailability`, both dialects): when on, subtract
   `maintenance_successful_checks` / `maintenance_checks` on rollup rows and skip
   `maintenance = true` raw rows. Pass the flag in (signature change on `db.Service`), and key the
   `availabilityStatsCache` on it or invalidate it when the parameter changes.
4. **Availability table** (`service.go` `GetAvailability`): same exclusion so the check page's
   table, strip and the dashboard agree.
5. **dash0**: `maintenance` in `lib/availability-status.ts` (blue cell, tooltip "Scheduled
   maintenance", reuse the status page wording), handled in `uptime-strip.tsx` and
   `availability-strip.tsx`; types in `api/hooks.ts`.
6. **Out of scope**: badges and the uptime report (say so in the docs).
7. **Docs**: OpenAPI (`maintenance` status, new fields), `web/docs/docs/features/maintenance-windows.md`
   and the dashboard page, MCP tool text if it describes availability.

### Tests

- `availability` handler: org buckets and check buckets with maintenance-tagged probes, setting
  on (maintenance cell, effective percentage) and off (positive control: unchanged numbers).
- `GetOrgAvailability`: SQLite and Postgres, raw and rollup rows tagged `maintenance`, on/off.
- Stats cache: toggling the parameter does not serve stale percentages.
- dash0 Vitest: the classifier twin's `maintenance` cases; a strip renders a blue
  `data-status="maintenance"` cell.
- Before/after screenshots of the dashboard glance strip with an active maintenance window.

## Open questions

1. **Scope of the switch.** Recommended: one org parameter `availability.exclude_maintenance`,
   on by default, applied to every dash0 availability surface (dashboard strips and tiles,
   check page strip and table). Trade-off: one more setting, but internal views agree with the
   public page by default and a team that wants raw numbers can turn it off. Alternative:
   always exclude with no setting (simpler, but no way to see the raw view), or follow each
   status page's setting (ambiguous: a check can sit on several pages).
2. **Show maintenance cells in blue** (like the status page) rather than green? Recommended:
   blue, so planned failures stay visible and an unplanned outage outside the window keeps its
   red.

## Resolved open questions

1. Add one org parameter `availability.exclude_maintenance`, on by default, and apply it to every dash0 availability surface (dashboard strips and tiles, check page strip and table). (autopilot: recommended answer)
2. Show maintenance cells in blue, like the status page, so an unplanned outage outside the window keeps its red. (autopilot: recommended answer)

## Closing the issue

This spec closes #1330. The implementing PR body **must** carry a `Closes #1330` line. When the
spec is archived to `specs/done/`, verify the issue is closed and, if the merge did not close
it, close it by hand:

    gh issue close 1330 --comment "Implemented by <PR or commit>; spec: <archived spec path>"
