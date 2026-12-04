---
model: sonnet
effort: low
---

# Keep daily rollups for a full year by default (2 → 13 months)

## Source

Florent asked whether the `day → month` rollup should wait longer. Raw rows become
hourly after a day and hourly rows become daily after a week, so waiting about a year
before rolling days into months looked like the natural next step.

## Problem

The default daily retention (`performance.aggregation_retention_day_months`) is `2`.
Retention `N` keeps the current period plus `N − 1` completed ones, so `2` keeps this
month and last month: 32 to 62 days of daily rows depending on the date.

That is shorter than the longest view that needs per-day rows:

- **Status-page and badge uptime bars** (`internal/uptimebar`, per-bucket union over
  `raw + hour + day`) deliberately leave out the `month` tier: a month row cannot be
  attributed to one day. Days older than the day-tier horizon render as "no data".
  Status pages offer a `90d` history (`historyPeriod`), so with the default `2`, a
  90-day bar viewed on 4 December shows "no data" from early September to 31 October,
  about 57 of its 90 days. The data exists, only at month granularity.
- The dashboard's `last365` views and any per-day chart over a year hit the same wall.
- The rollup is lossy and one-way: once days are merged into a month row, the per-day
  breakdown is gone (unless the result archive is enabled). Raising the setting later
  does not bring it back. Lowering it is cheap and immediate. So the safe default is the
  longer one.

## Decision

Set the default to **13**: the current month plus 12 completed months, which always
covers at least 365 days. `12` would keep only 11 to 12 months, so a 365-day bar would
still lose up to a month at its oldest end.

The reasoning is not "day, week, so year". The setting should cover the longest
per-day view the product shows (90 days today, 365 in the dashboard), and a year is
also what people use for year-over-year comparisons and yearly SLA reviews.

### Cost

Per (check, region) at a 60 s interval, the steady-state row count goes from about
1 440 raw + 168 hourly + 32–62 daily ≈ 1 650 to 1 440 + 168 + 366–396 ≈ 2 000: about
+20 % rows. Checks running more often than once a minute have proportionally more raw
rows, so the relative increase is smaller. Daily rows carry no `output` blob, so the
increase in bytes is smaller still.

Long windows that fold whole tiers (`WindowAvailability`: `365d`, `ytd`) now read up to
~365 day rows per (check, region) instead of 12 month rows. They are folded in the
database (`AggregateResultBuckets`, one `GROUP BY`) on `results_aggregated_idx`, so this
is an index range scan, not rows shipped to Go.

### Not done here

Dropping the `month` tier altogether (daily rows kept forever, ~365 rows per check and
region per year) was considered. It is a bigger change (consumers, coverage tiers, the
terminal-tier invariant) for a small extra gain once 13 months are kept. Left for later
if multi-year per-day views are ever needed.

## Changes

- `jobtypes.defaultRetentionDayMonths` and `systemconfig.DefaultRetentionDayMonths`:
  `2` → `13` (kept in sync, both pinned by tests).
- dash0 Server → Aggregation tab: placeholder default `13`.
- Docs (`configuration/data-retention.md`) and wiki (`features/results-aggregation.md`).

## Upgrade behaviour

- A deployment that never set the value gets `13` on the next aggregation run; no
  restart and no re-aggregation. The `day → month` stage simply stops finding eligible
  days until they are 13 months old.
- Days already rolled up into month rows stay monthly. Daily history builds up again from
  the upgrade on, so a 90-day bar is fully filled about three months after the upgrade.
- A deployment with an explicit env var or DB parameter keeps its value.
