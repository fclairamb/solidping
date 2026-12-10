---
model: opus
effort: high
---

# One availability policy for planned maintenance, shared by every surface

Follow-up to #1317 (status pages) and #1331 (dashboard): both made planned maintenance stop
counting as downtime, each with its own code, and the uptime report email and the badges
were still counting it.

## Problem

The data was already shared: every result recorded during an active maintenance window is
tagged (`results.maintenance`, rolled up as `maintenance_checks` /
`maintenance_successful_checks`), and `uptimebar.BucketStats` carries the subset as
`MaintTotal` / `MaintUp`. What each surface reimplemented was the decision:

| Surface | Before |
|---|---|
| Status pages | own per-page setting, local exclusion code |
| SLOs | own per-SLO setting |
| Dashboard tiles | org setting, read by a private helper, exclusion pushed into the `GetOrgAvailability` SQL (both dialects) |
| Dashboard strips, availability API | org setting, read by a second copy of the same helper |
| Uptime report email | counted maintenance |
| Badges (text and uptime bar) | counted maintenance |

## Change

- `uptimebar.Policy` (`server/internal/uptimebar/policy.go`) is the one place that decides
  whether maintenance probes count: `Apply`, `ApplyAll`, `Pct`, `Classify` (blue
  `maintenance` status for a bucket that failed only during maintenance) and
  `BucketStats.MaintenanceCounts`.
- `uptimebar.OrgPolicy` resolves the org's `availability.exclude_maintenance` parameter
  (absent = on). The dashboard tiles, the availability API, badges and the uptime report all
  use it.
- Status pages and SLOs keep their own explicit setting (public or contractual numbers an org
  may want to keep apart from its dashboard) and build a `Policy` from it.
- `db.Service.GetOrgAvailability` no longer takes `excludeMaintenance`: it returns the
  maintenance subset alongside the totals (`AvailabilityCounts.MaintSuccess` / `MaintTotal`)
  and the caller applies the policy. The SQL is the same for every policy. On Postgres the
  subset is read by two extra queries on new partial covering indexes (migration
  `057_v0_67_0`, `results_raw_org_maint_idx` / `results_aggregated_org_maint_idx`), so the
  four aggregates stay index-only scans; adding the maintenance columns to the existing two
  queries would have turned the migration 048 index-only scans into heap scans.
- Uptime report email: percentages and the period-over-period delta use the policy; a
  maintenance day in the daily strip is blue, and the legend explains it when one is shown.
- Badges: the availability text and the uptime bar use the policy; a maintenance bucket is
  blue with a "maintenance" tooltip.

## Decisions

- Badges follow the org setting rather than getting a per-badge query parameter: a badge
  describes the check, and the org already says how its availability reads.
- A period measured only during maintenance has nothing countable left, so it reads "no data"
  in the report headline, as on the dashboard.
