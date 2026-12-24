---
model: sonnet
effort: high
---

# The dashboard hides the runs that failed without opening an incident

GitHub Issue: https://github.com/fclairamb/solidping/issues/1745

## Source

The reporter runs 50 to 100 checks and wants the last failures of all of them on the dashboard,
instead of opening the checks one by one. In the comments they narrowed the aim: "catch temporary
failures that didn't generate incidents".

The maintainer proposed three options and settled on **B**: a "Recent failures" card with one row per
check. Mockups (made-up checks):
[desktop](https://raw.githubusercontent.com/solidping/solidping/3af90e98b88cda106df415236736222f797dc626/.pr-screenshots/issue-1745/b-dashboard.png),
[phone](https://raw.githubusercontent.com/solidping/solidping/3af90e98b88cda106df415236736222f797dc626/.pr-screenshots/issue-1745/b-phone.png).

**Not in this delivery**: option C (the failures page) and the "View all" link the mockups show.

## Problem

- The dashboard shows what is broken now: the active incidents and the checks list, failing first
  (`web/dash0/src/components/dashboard/dashboard-page.tsx:663-711`). An incident opens after the
  confirmation period (2 minutes by default, `web/docs/docs/features/incidents.md:24`). A shorter
  failure leaves only a colored cell in the uptime strip, without the reason.
- `GET /api/v1/orgs/{org}/results?status=down&periodType=raw` lists every failed run
  (`server/internal/handlers/results/handler.go:32`), but one check failing every 30 seconds fills a
  page, so it cannot give one row per check. It also returns no count, by design
  (`PaginationResponse`, `results/service.go`), and does not take the dashboard filters (search,
  group, labels, check status).
- No index serves "the failed runs of an org". `results_raw_org_period_idx` (migration 048, Postgres
  only) holds every counted run, and an org can have hundreds of thousands per day.

## Why a spec

A new API endpoint with its OpenAPI entry, a migration (an index), UX choices the thread left open,
and far more than 4 files.

## Proposal

### 1. Endpoint: `GET /api/v1/orgs/{org}/checks/recent-failures`

It lives in the checks handler because it takes the list filters. Register it next to `/stats`
(`server/internal/app/server.go:1358`), on the same `orgChecks` group, ahead of the `/:checkUid` routes.

Parameters:

- `q`, `status`, `type`, `checkGroupUid`, `labels`: parsed by `ParseCheckFilter`, with the same 400s as
  `/checks/stats`. `status` is the check's current status, as on the list.
- `limit`: number of checks, default 10, max 50 (`base.ParsePageLimit`).

Response:

```json
{
  "data": [
    {
      "checkUid": "…", "checkName": "Billing database", "checkSlug": "billing-db",
      "checkType": "postgresql", "checkStatus": "up", "checkEnabled": true,
      "failureCount": 2,
      "incident": null,
      "failures": [
        { "uid": "…", "periodStart": "2026-12-24T17:51:08Z", "status": "down",
          "failureReason": "connection refused", "region": "us-east", "durationMs": 12 }
      ]
    }
  ],
  "total": 5,
  "window": { "periodStartAfter": "2026-12-23T18:05:00Z", "hours": 24 }
}
```

- `failures`: the last 5 failed runs, newest first. The first is the latest failure, so the row and its
  expansion come from one response and one definition of "failed".
- `failureCount`: all the failed runs of the check in the window. One run in one region counts for one.
- `total`: the number of checks with a failure, before `limit`.
- `incident`: `{ "uid", "number", "state" }` of the most recent incident of the check that was open at
  some point in the window, else `null` (question 2).

Rules:

- **Failed run**: a raw result in `down`, `timeout` or `error`, the set `?status=down` already uses
  (`mapStatusStringsToInts`, `results/service.go`). `warning`, `degraded` and `abandoned` are not failures.
  Inverted checks need nothing special: their stored status is already inverted (`resultinvert`).
- **Window**: the last 24 hours, whatever the 24h / 7d / 30d selector says. Raw results are kept 24 hours
  by default; if the server keeps less, `hours` is the retention. Resolve it with
  `systemconfig.ResolveReadSideRetention`, never from `cfg` directly (see `clampRawWindow`).
- **Checks**: non-deleted, non-internal, not a template, matching the filter, through
  `applyChecksFilter` and `db.CheckStatsScope`, as `GetMatchingChecksAvailability` does
  (`postgres.go:7811`). Leave out `ListNeverWorkedSampleUIDs`, as the stats do: a sample that cannot run
  from this server must not fill the card of a fresh install. Disabled checks stay, with their badge.
- **Maintenance**: see question 3.
- **Order**: see question 1. Ties break on the check uid, so the order is stable.

### 2. Database

- New `db.Service` method, implemented in both backends, for example
  `ListRecentFailures(ctx, orgUID, filter *models.ListChecksFilter, opts)`, returning the rows and the
  total. Two steps, so no blob is read for a row that is not returned:
  1. rank the checks: `GROUP BY check_uid` with `COUNT(*)` and `MAX(period_start)` over the failed runs of
     the window, restricted by the sub-select on `checks`, ordered, limited. The order of question 1 needs
     an `EXISTS` on the check's active incident here, before the limit (`idx_incidents_org_check_state`);
  2. for the checks kept, take the 5 newest uids of each with `ROW_NUMBER()` in a sub-select that reads
     only index columns, then load those results by uid (`output` is needed for the reason).
- Load the checks with `GetChecksByUIDs` and the incidents with `ListIncidents` (`CheckUIDs`,
  `ActiveSince` = start of the window, `Kinds` = `IncidentKindCheck`). No query per row.
- Migration `067`, both dialects, a partial index on the failed runs only, so it stays small:

  ```sql
  create index concurrently if not exists results_raw_failed_idx
      on results (organization_uid, check_uid, period_start desc) include (uid, maintenance)
      where period_type = 'raw' and status in (4, 5, 6);
  ```

  - Postgres: a plain `067_v0_78_0.up.sql` (autocommit, `--bun:split`, `drop index concurrently if exists`
    first), like `057_v0_67_0.up.sql`. `066` is a `.tx` file, so it cannot hold it.
  - SQLite has no `include` nor `concurrently`: put `uid, maintenance` after `period_start` in the key.
  - The query must state `period_type = 'raw'` and `status IN (4, 5, 6)` in the same form as the index,
    or the planner will not use it (SQLite is strict about this, see `applyPeriodTypeFilter`).
  - If v0.78.0 is tagged before this ships, name the file after the next release.
- No server cache at first: the index makes the query cheap, and a one-minute-old "recent" list is
  confusing. The dashboard polls it once a minute.

### 3. Reason

`failureReasonFor` (`server/internal/handlers/results/failure_reason.go:32`) is private to the results
package. Move it, with its fallbacks and its 300-character cap, to `server/internal/failurereason`
(which already imports `models`) and use it from both places. The text must match the "Failure reason"
column of the check page.

### 4. Dashboard card

New `web/dash0/src/components/dashboard/recent-failures-card.tsx` (`dashboard-page.tsx` is already 1364
lines), rendered between `ActiveIncidentsList` / `MyOnCallWidget` and the checks card.

- **Header**: "Recent failures", a count badge with `total`, and "Last 24 hours, one row per check" (from
  `window.hours`). No "View all".
- **Row**: chevron, time of the latest failure, check name, type, reason (truncated, full text in a
  tooltip), "41 failed runs", the incident link when there is one (`#42`), and the check's current
  status, with the same `effectiveStatus` + `StatusBadge` as the checks card. An "Up" badge means it
  recovered.
- **Expanding**: the whole row toggles it, with a real `<button aria-expanded>`. It lists the
  `failures`: time, reason, region, duration. Each opens
  `/orgs/$org/checks/$checkUid/results/$resultUid`. A last line, "Open check", goes to the check page.
  When `failureCount` is over 5, that line reads "Open check to see all 41 failed runs". Several rows can
  be open, and they stay open through a refresh (state keyed by `checkUid`).
- Links are never nested in the toggle button (axe `nested-interactive`, see the comment in
  `ChecksGlanceList`).
- **Time**: through `formatResultTime` (`web/dash0/src/lib/check-detail-format.ts`) or a sibling that
  shows the time alone for today and adds the day otherwise: the window always spans two days.
- **More than 10 checks**: a muted footer, "10 of 37 checks shown". Not a link.
- **No failure**: the card shrinks to one line, "No failed run in the last 24 hours". Under a filter that
  matches no check, the card is not rendered: the no-match card already says it.
- **Loading / error**: a skeleton, and `SectionError` with a retry. The card never blocks the page.
- **Phone**: two lines per row: check and time, then the reason; the count becomes "41×". Expanded runs
  hide the duration. No sideways scroll at 360px.
- **Data**: a `useRecentFailures` hook in `web/dash0/src/api/hooks.ts`, key `["recent-failures", org, filter]`,
  reusing `CheckStatsFilter` and `activeCheckStatsFilter`, `keepPreviousData`, enabled on `filterReady`,
  polled at `stretchWhileLive(RESULT_POLL_MS, checksLive)`. Add it to `refreshAll`, `isRefetching` and
  `latestUpdate`.
- **Live**: add `orgRoot("recent-failures")` to `checks.checks` in `LiveEventsContext.tsx`, **not** to
  `checks.results`: a hint arrives on nearly every run (see the comment there).
- `data-testid`: `recent-failures`, `recent-failures-count`, `recent-failures-empty`, `recent-failure-row`
  (with `data-check-name`), `recent-failure-toggle`, `recent-failure-run`, `recent-failure-incident`,
  `recent-failure-open-check`.
- Strings in every locale of `web/dash0/src/locales` (the parity tests enforce it), with plural forms.
- Add the expandable row to the design reference if no shipped primitive covers it
  (`collapsible.tsx` / `collapsible-section.tsx` exist).

### 5. API reference and docs

- `openapi.yaml`: the route and its schemas, then regenerate the client (`server/pkg/client`).
- `wiki/api-specification/checks.md`: the endpoint, next to `/checks/stats`.
- `web/docs/docs/features/dashboard.md`: a "Recent failures" section marked `Since v0.78` (check the next
  version when it ships): what counts as a failed run, the order, the 24-hour limit and its link to
  `configuration/data-retention.md`, the filters. Say in "Filters" that
  the card follows them. Update the French page as `web/docs/i18n/README.md` describes.

## Tests

- `server/internal/db/dbcontract/` (runs on both backends): one row per check; the count and the 5 newest
  runs; `down`, `timeout` and `error` count, `up`, `warning`, `degraded`, `abandoned` and rollup rows do
  not; a failure just before the window is out; another org's failures never show; internal, deleted
  and template checks are out; each filter returns only checks `ListChecks` returns for it; `total` is
  larger than the page; the order of question 1; the maintenance rule of question 3.
- Postgres and SQLite plan tests, like `org_availability_plan_postgres_test.go`: step 1 uses
  `results_raw_failed_idx` and never scans `results`. Existing plan tests still pass (the new index must
  not take their queries).
- `server/internal/handlers/checks/recent_failures_test.go`: response shape, an empty org gives `data: []`
  and `total: 0`, a raw retention below 24 hours shortens `hours`, never-worked samples are out, the
  incident is set for an active one, for one resolved in the window, and null for a blip and for one
  resolved before the window; an unknown `status` and a bad `limit` answer 400; an unknown org, 404.
- `failurereason`: the existing cases of `service_failure_reason_test.go` pass after the move.
- `recent-failures-card.test.tsx` (Vitest): rows, toggle and `aria-expanded`, empty line, error with retry,
  footer past 10 checks, singular and plural counts.
- Playwright, `web/dash0/e2e/dashboard-recent-failures.spec.ts`: a check that failed and recovered shows
  with its reason and "Up" while no incident is listed; expanding it and clicking a run opens the result
  page; a dashboard filter that excludes the check removes the row; at 360px the page does not scroll
  sideways.

## To verify

- `ListIncidents` with `ActiveSince` and no `States` returns both active and resolved
  incidents, and does not need a limit for up to 50 checks.
- `region`: whether to show the slug or a label (`regionDisplayLabel` needs the region definitions; the
  dashboard does not load them today).
- The insert and aggregation cost of one more partial index
  on `results`: only failed runs enter it, but compare `make bench-checks` before and after.

## Open questions

1. **In which order are the rows?** With 10 rows, a large outage would fill the card with checks that are
   already under "Active incidents" and hide the short failures the reporter is after.
   **Recommended**: checks without an active incident first, then the others, each part by latest failure
   first. All stay in the list, as the maintainer wants. Trade-off: the card is not strictly
   chronological, unlike the mockup, which has a down check on top.
2. **Does a row say that its failures opened an incident?** "Up" alone does not tell a blip from an
   incident that was resolved an hour ago. **Recommended**: yes, a small `#42` link to the most recent
   incident of the window, and nothing for a blip. Trade-off: one more query per load and one more element
   in the row.
3. **Do failures during a maintenance window count?** **Recommended**: follow the organization's
   availability setting (`uptimebar.OrgPolicy`): left out by default, like the availability figures of the
   same page. Trade-off: the count can be lower than the number of failed runs on the check page, which
   shows them all; the docs must say it.

## Closing the issue

This spec closes #1745. The implementing PR body **must** carry `Closes #1745`, so the squash-merge
closes it. When the spec is archived to `specs/done/`, verify the issue is closed and, if not, close it by
hand:

    gh issue close 1745 --comment "Implemented by <PR or commit>; spec: <archived spec path>"
