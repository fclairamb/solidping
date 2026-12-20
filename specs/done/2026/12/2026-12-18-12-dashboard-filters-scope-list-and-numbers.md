---
model: fable
effort: high
pr: dashboard-checks-list
---

# The dashboard cannot be narrowed to a group, a label or a search

GitHub Issue: https://github.com/fclairamb/solidping/issues/1556

Part 3 of three (see the table in `2026-12-18-10-dashboard-checks-list-full-and-server-ordered.md`).
**Implement part 1 first**: this spec filters the list part 1 builds.

## Source

On issue #1556 the reporter accepts filters as a substitute for pagination, "maybe similar filter as
on Dependency View". The maintainer's decision (2026-12-17): the dashboard gets the filter bar of
the checks page, because someone wants to see only the group "Production" or the label `env:prod`,
and the numbers of the page follow what the filter matches.

## Problem

- With part 1 the dashboard lists every check of the organization. An org of 300 checks has no way
  to look at the strips of one environment, one group or one type.
- The checks page has the bar: a search box and status, type, group and label filters, all kept in
  the URL (`web/dash0/src/routes/orgs/$org/checks.index.tsx:264` for the search params, `:2395-2475`
  for the bar). The dependency view uses the same `FacetedFilter`
  (`web/dash0/src/routes/orgs/$org/dependency-tree.tsx:30`). The dashboard route declares no search
  param at all (`web/dash0/src/routes/orgs/$org/index.tsx`).
- The numbers cannot follow a filter. `GET /api/v1/orgs/{org}/checks/stats` takes only `with`
  (`server/internal/app/openapi/openapi.yaml:2558`), its counters are one `GROUP BY` over the whole
  org (`GetCheckStatusCounts`, `server/internal/db/sqlite/sqlite.go:7516`) and its availability
  folds every result of the org (`GetOrgAvailability`), both cached per organization
  (`server/internal/handlers/checks/stats.go`).

A filtered list under org-wide numbers ("15 checks, 100%" above 3 rows) is worse than no filter, so
the list and the numbers ship together.

## Proposal

### 1. One filter bar, shared

- Extract the bar of the checks page and its URL state into a component and a hook under
  `web/dash0/src/components/checks/` (for example `ChecksFilterBar` and `useChecksFilters`): the
  search box with its debounce, the status, type, group and label filters, and "Reset filters".
  The checks page keeps its own controls next to it (group by, split view, scope for super admins).
- The checks page must behave exactly as before: its Playwright specs pass without a change.
- Add the bar to the design reference (`web/dash0/src/routes/orgs/$org/design-reference.tsx`), as
  `AGENTS.md` asks for a new shared pattern.

### 2. Dashboard: the bar, in the URL

- `routes/orgs/$org/index.tsx` validates the same search params as the checks page: `q`, `status`,
  `type`, `group`, `labels`. A dashboard URL with a filter is shareable and survives a reload. The
  sidebar's Dashboard link opens the page without a filter. Nothing is saved in the user
  preferences.
- The bar sits at the top of the page, under the header that holds the 24h / 7d / 30d selector: it
  scopes everything below it, like that selector. On a phone the filters scroll sideways in their
  own strip, as on the checks page (spec 2026-09-30-02).
- The list of part 1 passes the filters to `useInfiniteChecks`. `GET /checks` already takes all of
  them, and `sort=attention` keeps its order under a filter.
- The banner and the tiles read the filtered stats (below). Their links to the checks page carry
  the active filter: the "Down" tile of a dashboard filtered on a group opens
  `/checks?status=down&group=<slug>`.
- The empty-org onboarding (`isEmptyOrg`, `dashboard-page.tsx:320`) keeps reading the unfiltered
  total. A filter that matches nothing shows "No check matches these filters" with the reset
  button, never the onboarding.
- While a filter is active, the header says so next to the organization name (for example a
  "Filtered" badge), so a screenshot of the page cannot be read as the whole organization.

### 3. Server: `checks/stats` takes the filters of the list

- `GET /api/v1/orgs/{org}/checks/stats` accepts `q`, `status`, `type`, `checkGroupUid` and `labels`,
  parsed by the same code as `GET /checks` (`server/internal/handlers/checks/handler.go`), with the
  same 400 on an unknown token. No parameter means today's response, byte for byte.
- Counters: `GetCheckStatusCounts` takes a `*models.ListChecksFilter` and applies
  `applyChecksFilter` (`sqlite.go:2356`, `postgres.go:2373`), the function the list and the label
  suggestions already share, so the three can never disagree on which checks match. Its scope stays
  non-deleted and non-internal.
- Availability: restrict both tiers to the matching checks. `GetChecksAvailability`
  (`sqlite.go:7578`, `postgres.go:7624`) already does it from a list of UIDs. Prefer a sub-select on
  the filtered checks over a literal list of thousands of UIDs, and check with `EXPLAIN` on both
  engines that each tier still uses its partial index (the reason the query is split in two, see
  the comment above `GetOrgAvailability`).
- Cache (`stats.go`): the unfiltered entries keep their keys and TTLs. Filtered counters are not
  cached (one cheap `GROUP BY` on `checks`). Filtered availability is cached 5 minutes under the
  organization, the maintenance policy and a canonical form of the filter (sorted keys and values),
  shares the existing single-flight, and lives in a bounded map (oldest entry dropped), so hand-made
  filters cannot grow the process. `invalidate(orgUID)` drops every entry of the organization.
- `openapi.yaml`: the new parameters on `getCheckStats`, and the sentence "Org-wide check counters"
  reworded.

### 4. Active incidents

The incidents list only filters by `checkUid`, at most 100 of them (`openapi.yaml`, `listIncidents`),
so the "Active incidents" card and tile cannot follow a filter that matches more checks than that.
In this spec, while a filter is active, the card and the tile stay org-wide and say so ("all
checks"). See open question 2.

### 5. Docs and changelog

- `web/docs/docs/features/dashboard.md`: a "Filters" section (what the bar filters, that the numbers
  follow, that the URL can be shared), with the version that ships it. API reference: generated
  from `openapi.yaml`.
- Changelog: follow `wiki/conventions/changelog.md`.

## Tests

- Go, both engines: for each filter alone and for two combined, the `total` of `checks/stats`
  equals `pagination.total` of `GET /checks` with the same parameters; `byStatus`, `enabled` and
  `disabled` match a count done on the fixture.
- Go, both engines: the filtered availability equals `GetChecksAvailability` on the matching UIDs;
  a filter that matches nothing answers `null` availability, not 100.
- Go: no parameter returns the same body as before the change (golden); an unknown `status` token
  is a 400; a filtered request neither reads nor writes the unfiltered cache entry; creating a check
  drops the filtered entries of its organization; the filtered cache never holds more than its
  bound.
- Unit (dash0): the hook reads and writes the same URL params on both pages.
- Playwright, dashboard, org with two groups: choosing a group leaves only its rows, the total tile
  equals the number of rows, the URL carries `group=`, a reload keeps it, "Reset filters" brings
  every row back. A search that matches nothing shows the no-match state and not the onboarding
  (positive control: the same org without the search shows its rows). The "Down" tile opens the
  checks page with the same group filter.
- Playwright, checks page: the existing filter specs pass unchanged.
- Phone viewport: the bar scrolls sideways, the page does not.

## To verify

- The filtered availability of a group of 500 checks over 30 days answers in a time close to the
  unfiltered one on PostgreSQL. If the sub-select loses the partial index, resolve the UIDs first
  and send them in batches.

## Resolved open questions

1. Put the filter bar at the top of the page, above the banner and the tiles. (autopilot: recommended answer)
2. Active incidents do not follow the filter in this PR: label them "all checks" while a filter is active; filters on `GET /incidents` come in a follow-up spec. (autopilot: recommended answer)
3. Do not remember the last filter per user; the URL carries it. (autopilot: recommended answer)
4. No history-based filter here. (autopilot: recommended answer)

## Open questions

1. **Where does the bar go: top of the page, or in the header of the checks card?**
   Recommended: top of the page. It changes the banner and the tiles, so it must sit above them.
   Trade-off: one more row on the landing page of a small org, where nobody filters 5 checks.
2. **Should the active incidents follow the filter in this PR?**
   Recommended: no, label them "all checks" while a filter is active, and add the filters of the
   checks list to `GET /incidents` in a follow-up spec. Trade-off: one card of a filtered dashboard
   stays org-wide for a release.
3. **Remember the last filter per user?**
   Recommended: no. The URL carries it, as on the checks page, and a landing page that opens
   filtered hides a failing check outside the filter.
4. **A filter on the history ("had a problem in the period"), which is what makes 300 strips
   readable?**
   Recommended: not here. It filters on aggregated results, not on a column of `checks`, and needs
   its own spec once the reporter confirms the need.

## Closing the issue

The PR that implements the three specs closes #1556: its body **must** carry a `Closes #1556` line.
When this spec is archived to `specs/done/`, verify the issue is closed and, if the merge did not
close it, close it by hand:

    gh issue close 1556 --repo fclairamb/solidping --comment "Implemented by <PR or commit>; spec: <archived spec path>"
