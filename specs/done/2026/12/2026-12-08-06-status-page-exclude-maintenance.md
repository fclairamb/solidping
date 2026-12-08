# Status pages: planned maintenance is not downtime

Issue #1315.

## Problem
A maintenance window silences incidents and shows "Scheduled Maintenance" on
the public page, but the page still counts the failures of the window: the
bars turn amber or red for the whole history period, and both the component
and the page-level uptime percentages go down. Customers who host services for
their own clients sign contracts that exclude planned maintenance from the
availability report, so the public page contradicts the contract.

SLOs already have `excludeMaintenance` (spec 2026-08-20-01). That spec tagged
every result recorded during an active window (`results.maintenance`, carried
up the rollup tiers as `maintenance_checks` / `maintenance_successful_checks`)
and kept `uptimebar.BucketStats.MaintUp` / `MaintTotal`, but only the SLO read
path subtracts them: "status pages and badges keep showing raw availability".

## Decisions (Florent, 2026-12-08)
- A status page setting `settings.availability.excludeMaintenance`, **on by
  default** (nil = true). Planned maintenance is not downtime.
- When on, maintenance-tagged probes leave every bar color and every
  percentage of the page: the per-bucket availability, the per-component
  overall percentage, the page-level mean, the no-JS page.
- A bar is **"maintenance"** (blue, the color the page already uses for
  maintenance) when it was measured only during maintenance, or when it failed
  during maintenance and is up once those probes are removed. A real outage
  outside the window keeps its amber or red: the planned failures stay
  visible, an unplanned one is never hidden by a window.
- The strip under the response-time chart follows the same rule. Its points
  carry the remaining counts plus `maintenanceChecks` / `maintenanceFailures`,
  so status0 classifies a merged multi-region slot the same way.
- No migration, no backfill: tagging exists since 2026-08, so a page reads the
  right numbers for every window recorded since then.
- Badges, the uptime report and the dash0 availability strips keep counting
  maintenance. Converging them is a separate change.

## Implementation
- `uptimebar.StatusMaintenance` and `ClassifyStatsExcludingMaintenance`
  (`classify.go`): returns the bucket without its maintenance probes and its
  status.
- `models.AvailabilitySettings.ExcludeMaintenance` +
  `EffectiveExcludeMaintenance()`; wired through the create/update input and
  the settings response.
- `statuspages`: `fillAvailabilityPoint` for the daily and hourly bars,
  `buildResponseTimeData` for the chart strip.
- The response-time seam (`AggregateResponseTimeBins`, both dialects) also
  folds `maint_total` / `maint_up`, so the newest, still-raw slots carry the
  tag like the rollups do. The parity tests cover it.
- status0: the "maintenance" availability status, tooltip "Scheduled
  Maintenance", the twin of the classifier in `lib/availability-status.ts`.
- dash0: "Exclude planned maintenance from availability" switch in the page's
  display options (edit mode, next to the thresholds), in five locales.
- No-JS page: a blue `maint` bar.
- Docs: status pages, maintenance windows, OpenAPI, the MCP schema text.

## Tests
- `uptimebar`: the classifier table (no maintenance keeps the plain rule,
  maintenance-only bucket, failures only in the window, outage outside it).
- `statuspages`: daily bars and overall percentage with the setting on and
  off (positive control), the chart strip, the default.
- Seam parity tests with maintenance-tagged probes, SQLite and Postgres.
- status0: the classifier twin and the multi-region sums.
