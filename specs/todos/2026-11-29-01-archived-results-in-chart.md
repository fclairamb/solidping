---
model: sonnet
effort: medium
pr: batch
automerge: false
---

# The chart of a zoomed past window does not draw the archived individual results

## Problem

Since #1098 the individual results a compaction deleted are read back from the
result archive. On the check page
(`web/dash0/src/routes/orgs/$org/checks.$checkUid.index.tsx`) they reach the
results **table** through the "Show the N individual results" button
(`data-testid="show-archived-results"`, line 2012), but the **chart** only draws
them in one case.

Observed on a 1-minute check, zoomed on a window three days old:

| Window | Chart draws |
|---|---|
| 1 hour | the 60 individual results, from the archive |
| 2 hours | 2 hourly points |

The cause is `chartRollupTier` (`web/dash0/src/lib/chart-window.ts:71`): raw is
the tier only for an "hour" range, or a "day" range of a check slower than 5
minutes. That rule was written for live data. For a past window whose detail is
archived, a user who zooms on a 2 to 24 hour incident sees a nearly flat line, and
after clicking the button the table shows 120 rows while the chart still shows 2.

## Proposal

1. When the archived rows of the window are shown (`showArchived`, line 692), the
   chart draws them: the rows loaded for the table (`archivedResults`, line 694)
   replace the rollup points of the window, as individual points with their
   status, exactly as raw points are drawn for a live hour view. One click feeds
   both the table and the chart; no second fetch.
2. The chart needs **all** the rows of the window, not the first page: the query
   at line 694 asks for `size: 1000`. Load every page up to
   `ARCHIVE_MAX_RESULTS` (`chart-window.ts:288`, 10,000, the limit the button
   already enforces) before drawing, and show the existing chart loading state
   meanwhile. The table keeps its own paging.
3. Automatic case, no click: when the window count (sum of `totalChecks` of the
   rollup rows already loaded, the number the button shows) is at most
   `ARCHIVE_CHART_AUTO_MAX` (new constant next to `ARCHIVE_MAX_RESULTS`, 1,500:
   a day of a 1-minute check), the page behaves as if the button had been
   clicked. The 1 hour case that already works goes through the same path, so
   there is one rule instead of two.
4. Region and status filters, the pinned selection (`graphSelected`) and the
   stats line under the chart ("Samples", min, avg, p95) are computed from the
   individual rows when they are drawn.
5. Zooming to another window resets to rollups until its own rows are loaded
   (the click is already remembered per window, line 690).
6. Nothing changes when the detail is not archived
   (`archived-results-none`) or over the limit (`archived-results-too-many`):
   the chart keeps the rollup points.
7. Docs: `web/docs/docs/configuration/result-archive.md`, section "Reading
   archived results": say the chart shows them too.

## Tests

- `web/dash0/src/lib/chart-window.test.ts`: the rule that picks individual rows
  vs rollups for a past window: archived and under the auto limit → individual;
  archived, over the auto limit, not clicked → rollups; clicked → individual;
  not archived → rollups; over 10,000 → rollups.
- `web/dash0/e2e/check-archived-results.spec.ts` (stubs the API, as today):
  a 2 hour archived window draws as many chart points as the stub returns, not
  2; a window over the auto limit draws rollups until the button is clicked, then
  the individual points; a stub answering in two pages draws the points of both;
  the not-archived window still draws rollups (positive control for the first case).

## To verify

- How the chart component takes its points (`useChartWindowResults`,
  `web/dash0/src/api/hooks.ts:2595`): whether the archived rows can be passed as
  its raw pass, or need a prop on the chart.
- Whether the table really shows only the first 1,000 archived rows of a larger
  window today (line 694, `size: 1000`), in which case the button label
  overstates what it loads: fix it in this spec if so.
- The time axis of a zoomed window: on the 2 hour window above it ran to 04:00
  for a window ending at 03:00.

## Open questions

- Automatic drawing under 1,500 results, without a click. Recommended: yes; the
  1 hour case is already automatic and the fetch is small.
- Between 1,500 and 10,000 results the chart shows them only after the click.
  Recommended: yes; drawing 10,000 points unasked makes zooming slow.

## Resolved open questions

- Under 1,500 results, the chart draws the archived individual results
  automatically, without a click. (autopilot: recommended answer)
- Between 1,500 and 10,000 results, the chart shows them only after the
  "Show the N individual results" click. (autopilot: recommended answer)
