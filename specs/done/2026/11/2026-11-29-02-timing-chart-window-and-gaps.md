---
model: sonnet
effort: medium
pr: batch
automerge: false
---

# The timing breakdown chart hides missing data and ignores the zoomed window

## Problem

On the check page, the "Response time" and "Timing" views of the same window can
look like two different periods. Observed on a window of 89 hourly rollups of
which only 3 carried phase metrics (`connect_time_ms`, `dns_time_ms`...), one per
day, with identical values:

| | Response time | Timing breakdown |
|---|---|---|
| Points | 89, with dots | 3, no dot |
| Time axis | the zoomed window (Mon 04:00 to Thu 21:00) | first to last point that has metrics (Nov 24 to Nov 26) |
| Ticks | weekday + hour | `Nov 24, Nov 24, Nov 25, Nov 25, Nov 26` (date only, repeated) |
| Missing data | n/a | flat bands drawn across two 24 h holes |

Nothing tells the user that 86 of the 89 buckets have no timing data: three
points are stretched into a full, continuous, perfectly flat chart.

Causes, in `web/dash0/src/components/checks/timing-chart.tsx`:

1. The X axis is `domain={["dataMin", "dataMax"]}` (line 168): it fits the rows
   that have metrics, not the window the page is showing.
2. The areas use `connectNulls` (line 216), and `buildTimingSeries`
   (`web/dash0/src/lib/http-timing-series.ts`) only yields the rows that have
   phase metrics: a bucket without them is neither a point nor a gap.
3. The tick format is chosen from the span of the series (line 107-108,
   `"MMM d"` above 36 h): with 5 ticks over 2 days the same date repeats. The
   response time chart has its own tick logic.
4. No dots, so the user cannot see how many measurements the bands rest on.

## Proposal

1. **Same X axis as the response time chart**: the domain is the window being
   shown (the zoom when there is one, else the range), and the ticks come from
   the same helper as the response time chart, so the two views of one window
   line up and switching view does not move the time scale. Extract that helper
   if it is local to the other chart.
2. **One slot per bucket of the window**: build the series from every row the
   window returns (`useChartWindowResults`, line 78), with `null` phases for a
   row without timing metrics, and drop `connectNulls`. A hole in the data is a
   hole in the chart.
3. **Dots**: draw a dot per point on the top band when the point count is small
   enough to read (same threshold as the response time chart), and always for an
   isolated point (a point whose neighbours are both `null` would otherwise be
   invisible in an area chart).
4. **Coverage note**: when fewer than all the buckets have timing data, show
   under the chart "Timing data for N of M periods" (i18n, every locale;
   `data-testid="timing-coverage"`). Nothing when coverage is complete.
5. When no bucket of the window has timing data, keep the existing empty state.
6. Design reference page: update the timing chart example if its props change.

## Tests

- `web/dash0/src/lib/http-timing-series.test.ts`: rows with and without phase
  metrics → one entry each, `null` phases for the latter, order kept; all rows
  without metrics → the empty result the empty state relies on.
- Unit test of the shared tick/domain helper: a 4 day window gives distinct tick
  labels; the domain is the window even when the data covers a part of it.
- Playwright (`web/dash0/e2e/`, API stubbed): a window of 10 hourly rows, 3 with
  metrics, not adjacent → the coverage note reads "3 of 10", the first and last
  tick labels equal those of the response time view of the same URL, and the
  chart has 3 dots; the same window with 10 of 10 → no coverage note (positive
  control for the note).

## To verify

- Where the response time chart computes its domain and ticks, and whether it
  can be shared as is.
- Whether a raw (non-rollup) window can also return rows without phase metrics
  (failed results, non-HTTP steps): the same gap rule then applies.

## Open questions

- A failed result usually has no complete phases. Should its slot be a gap, or a
  marked point? Recommended: a gap; the response time view already shows the
  failure.

## Resolved open questions

- A failed result without complete phases is drawn as a gap, not a marked point:
  the response time view already shows the failure. (autopilot: recommended answer)
