---
model: fable
effort: high
pr: dashboard-checks-list
---

# The dashboard's checks card stops at 100 checks and can miss a failing one

GitHub Issue: https://github.com/fclairamb/solidping/issues/1556

Part 1 of three, one implementation PR (`pr: dashboard-checks-list`):

| Spec | What it covers |
|---|---|
| `2026-12-18-10` (this one) | The card lists every check, ordered by the server, loaded as the user scrolls |
| `2026-12-18-11` | Recent activity leaves the page, "My on-call" moves above the list |
| `2026-12-18-12` | The filter bar of the checks page on the dashboard, and the numbers follow it |

## Source

Issue #1556 asks for pagination of "Checks at a glance" past its 100 rows. In the thread the reporter
says what they are after: the colored strips of many checks at once over a period ("a historical
heatmap"), not the current status, and that filters would be a good substitute for pagination.
Discussion #1107 was the same need from another self-hosted user (78 container checks, all wanted on
the first page), answered by the 10 / 25 / 50 / 100 selector of spec
`specs/done/2026/11/2026-11-29-03-glance-rows-choice.md`.

Two users, same request: the landing page should show every check with its strip. The maintainer's
decision (2026-12-17): the card stops being a sample. It becomes the full list, failing checks first.

## Problem

- The card cannot show more than 100 checks. `GLANCE_ROW_OPTIONS` tops out at 100
  (`web/dash0/src/components/dashboard/glance-order.ts:6`), the page asks for one page of 100
  (`GLANCE_PAGE_LIMIT`, `web/dash0/src/components/dashboard/dashboard-page.tsx:106` and `:233`), and the
  checks endpoint clamps `limit` to 100 (`server/internal/handlers/checks/handler.go:414`).
- **Past 100 checks the card can miss a failing check.** The page calls `GET /checks` with no `sort`,
  so it receives the 100 most recently created checks (`created_at DESC`, the default of
  `applyChecksOrdering`, `server/internal/db/sqlite/sqlite.go:2349`). The "needs attention first" order
  is then computed in the browser, on those 100 rows only (`orderChecksForGlance`,
  `glance-order.ts:36`). In an org of 300 checks, a check that is down and was created before the 100
  newest never reaches the card. The docs promise the opposite
  (`web/docs/docs/features/dashboard.md`, "The card lists the checks that need attention first").
  Found by reading the code, not reproduced: the Playwright test below is the reproduction.
- The row count is a per-user setting (`glanceRows`), a control that only exists because the list was
  capped.

## Proposal

### 1. Server: `sort=attention` on `GET /api/v1/orgs/{org}/checks`

A third value next to `group` and `targetHost` (`handler.go:463-475`), with the order the card uses
today, moved to SQL so it holds over the whole org:

| Bucket | Rows | Order inside the bucket |
|---|---|---|
| 0 | enabled, status not `up` and not `created` | `status_changed_at` descending, rows without one last, then `uid` |
| 1 | enabled, status `up` or `created` | name key ascending, then `uid` |
| 2 | disabled, whatever the stored status | name key ascending, then `uid` |

- Bucket 0 mirrors `isAttentionStatus` (`glance-order.ts:27`). A disabled check keeps its last status
  and is never an attention item (fclairamb/solidping-business#17).
- The name key mirrors the row label: the name, else the slug, compared without case, so `api` and
  `API` sort together as they do today with `localeCompare`. SQLite and PostgreSQL must return the same
  order: see the collation note of `sort=targetHost` (`server/internal/db/postgres/postgres.go:2287`).
- Keyset pagination with a composite cursor, built like the two existing sorts:
  `ListChecksFilter` (`server/internal/db/models/check.go:933`), `applyChecksCursor` and
  `applyChecksOrdering` in both engines (`sqlite.go:2283-2350`, `postgres.go:2300-2367`),
  `applyListCursor` and the cursor encoders (`server/internal/handlers/checks/service.go:1511`).
  A cursor of another sort is refused with `ErrInvalidCursor`.
- Every filter of the endpoint keeps working with this sort (`q`, `status`, `type`, `checkGroupUid`,
  `labels`, `internal`, `sample`): spec `2026-12-18-12` relies on it.
- The order moves while a client pages: a check that changes status between two requests changes
  bucket, so a page can repeat a row or skip one. This is accepted and documented in the OpenAPI
  description. The client removes duplicates by `uid`, and its periodic refetch reloads the loaded
  pages in order.
- `server/internal/app/openapi/openapi.yaml`: the `sort` parameter of `listChecks` lists `attention`
  and describes the three buckets. Any other value stays a 400.

### 2. Dashboard: one endless list

In `dashboard-page.tsx`:

- Replace `useChecks` (`:233`) and `orderChecksForGlance` with
  `useInfiniteChecks(org, { with: "last_result,last_status_change", sort: "attention", limit: 50 })`
  (`web/dash0/src/api/hooks.ts:1056`), and one sentinel under the last row that loads the next page,
  as the checks page does (`web/dash0/src/routes/orgs/$org/checks.index.tsx:1778`). Keep the existing
  refetch cadence (`CHECKS_LIST_POLL_MS`), which is what keeps status and latency fresh.
- Delete `GLANCE_PAGE_LIMIT`, the sorting of `orderChecksForGlance`, `GLANCE_ROW_OPTIONS`,
  `glanceRowsOrDefault` and the `glance-rows-select` control. Keep `isAttentionStatus` and
  `effectiveStatus`: the rows still use them.
- Strips: `GET /availability/buckets` takes at most 100 check UIDs
  (`MaxOrgBucketChecks`, `server/internal/handlers/availability/org_buckets.go:19`). Send one request
  per loaded page of checks, each with its own query key, so loading page 3 does not refetch the strips
  of pages 1 and 2. Same window, cell width and poll interval as today
  (`glanceStripWindow`, `RESULT_POLL_MS`).
- States: the current skeleton for the first page, a small loading row while a next page loads, the
  existing `SectionError` with retry when a page fails, and a last line "All {{count}} checks shown"
  in place of the `checks-glance-footer` link.
- Rendering cost: each row gets `content-visibility: auto` with a `contain-intrinsic-size` equal to
  the row height, so rows outside the viewport cost neither layout nor paint. No windowing of the DOM
  in this spec (see "To verify").
- The card is no longer a sample: title "Checks" with the total count from the stats, a description
  that says failing checks come first, and the "View all" link renamed "Manage checks" (it opens the
  checks page, where checks are edited, grouped and imported). Keep the test ids `checks-glance` and
  `glance-row`. Update every locale of `web/dash0/src/locales/*/dashboard.json` through the repo's
  usual translation flow.

### 3. The `glanceRows` preference

dash0 stops reading and writing it. The server keeps accepting and returning it
(`server/internal/db/models/auth.go`, `server/internal/handlers/auth/preferences.go`), and
`openapi.yaml` marks it `deprecated: true` with "no longer used by the dashboard". Removing a field
from a released API breaks the SDKs generated from the spec.

### 4. Docs and changelog

- `web/docs/docs/features/dashboard.md`: rewrite the "Checks at a glance" section (new title, the
  order, no row selector, every check listed), with the version that ships it, following the docs
  rule of `AGENTS.md` (never a version that is not released). Handle the French page as
  `web/docs/i18n/README.md` says.
- Changelog: follow `wiki/conventions/changelog.md`.

## Tests

- Go, both engines, `sort=attention`. Fixture: an enabled check down since T1, an enabled check in
  warning since T2 (later than T1), enabled up checks named `b` and `A`, an enabled `created` check, a
  disabled check that was down, a disabled check that was up. Expected: warning, down, then the
  healthy ones by name without case, then the two disabled ones by name.
- Go: walking the same fixture with `limit=2` returns every check exactly once; a `sort=group` cursor
  sent with `sort=attention` is a 400; the sort combined with `status`, `q` and `checkGroupUid`
  returns the filtered set in the same order; an unknown sort is still a 400.
- Unit (dash0): the strips are requested per page of checks, and a new page does not change the query
  keys of the previous ones.
- Playwright (`web/dash0/e2e/dashboard.spec.ts`), org with 120 checks where the oldest one is down:
  that check is the first `glance-row` (this fails before the change, it is the reproduction of the
  defect); scrolling to the end brings the row count to 120 and every row has a strip; the row
  selector is gone. Positive control for "the selector is gone": the card title is rendered.
- Mobile viewport: the list scrolls with the page, no horizontal scroll, the last line is reachable.

## To verify

- A page of 50 checks with their strips over 30 days answers fast enough on SQLite and PostgreSQL
  that scrolling never waits on it. If not, lower the page size before touching the query.
- With 1,000 checks all loaded (seeded org, Playwright with a 4x CPU throttle on a phone viewport),
  scrolling stays smooth with `content-visibility: auto`. If it does not, keep only the rows near the
  viewport in the DOM, and say so in the PR.

## Resolved open questions

1. Page size is 50. (autopilot: recommended answer)
2. Deprecate `glanceRows` and keep accepting it. (autopilot: recommended answer)
3. Do not window the DOM now; use `content-visibility` and measure first. (autopilot: recommended answer)
4. Rename the card from "Checks at a glance" to "Checks". (autopilot: recommended answer)

## Open questions

1. **Page size: 50 or 100?**
   Recommended: 50. It is one screen and a half on a desktop, the first paint is lighter than today's
   100, and the next page loads before the user reaches the end.
2. **`glanceRows`: deprecate or remove?**
   Recommended: deprecate and keep accepting it. Trade-off: a dead field stays in the API until a
   later cleanup.
3. **Window the DOM now (only the rows near the viewport exist), as a contributor does in their own
   product with windows of 25 rows?**
   Recommended: not now. `content-visibility` gives most of the gain for one CSS rule, and windowing
   costs find-in-page and scroll restoration. Measure first (see "To verify").
4. **Keep the name "Checks at a glance"?**
   Recommended: no, "Checks". The glance is the banner and the tiles above; a list of every check is
   not one.
