---
model: sonnet
effort: medium
pr: batch
automerge: false
---

# The dashboard's "Checks at a glance" card shows 10 checks and the number cannot be changed

## Problem

From GitHub Discussion #1107 (Ideas).

The "Checks at a glance" card of the dash0 dashboard is capped by a constant: `GLANCE_LIMIT = 10`
(`web/dash0/src/components/dashboard/glance-order.ts:5`, applied by the `slice` at line 49). The page already
loads up to 100 checks for that card (`GLANCE_PAGE_LIMIT = 100`, `dashboard-page.tsx:95`), so the cap is only a
display choice.

A self-hosted user with 78 container checks wants them all on the first page. They rewrite the minified bundle
through their reverse proxy (a `sub_filter` on the constant) and have to find the new minified name at every
release. Nothing in the product lets them choose.

## Proposal

1. Add a per-user preference `glanceRows`, with the values 10, 25, 50 and 100. Empty means 10, so nothing
   changes for existing users. Follow `dashboardWindow` end to end:
   - `server/internal/db/models/auth.go:164-192` (field, allowed values, `IsEmpty`);
   - `server/internal/handlers/auth/preferences.go:20-66` (request field, validation error);
   - `web/dash0/src/lib/preferences-sync.ts:20-24` (`UserPreferences`);
   - `server/internal/app/openapi/openapi.yaml` (the preferences schema).
2. `orderChecksForGlance(checks, limit)` takes the limit as a parameter (`glance-order.ts:26`); keep the
   attention-first order. `dashboard-page.tsx:255` passes the user's choice.
3. Add the selector to the card header (10 / 25 / 50 / 100), built from a primitive of the design reference,
   with `data-testid="glance-rows-select"`. A session that may not write preferences (demo, impersonation, see
   `preferencesSyncMode`) keeps the choice for the page only.
4. The footer link to the full list (`data-testid="checks-glance-footer"`, `dashboard-page.tsx:900`) stays,
   whatever the choice.
5. Document the option on the dashboard page of the docs site and add a `CHANGELOG.md` entry.

## Tests

- `glance-order` unit test: with 120 checks, each limit returns that many rows, attention items first; with
  fewer checks than the limit, all of them.
- Server test on `PATCH /auth/me {preferences}`: 25 is stored and returned by `/auth/me`; 7 and 1000 are
  refused with a validation error; an empty value resets to the default.
- Playwright (`web/dash0/e2e/dashboard.spec.ts`), in an org with more than 10 checks: the default shows 10
  `glance-row` (positive control); choosing 25 shows 25; after a reload the choice is still 25.
- Mobile viewport: with 100 rows the card scrolls with the page and the footer link is reachable.

## To verify

- `GET /api/v1/orgs/{org}/availability/buckets` (the card's strips) accepts 100 check UIDs in one call, in
  URL length and in response time on SQLite and Postgres. If not, the page batches the call.
- Rendering 100 strips does not make the dashboard janky on a phone; otherwise render the rows lazily.

## Open questions

- Should the card group its rows by check group, as the full list does? The author of the discussion groups
  their checks by host. Recommended: no, keep this spec to the row count; grouping is a separate change.
- Is 100 the right maximum? Recommended: yes, it is what the page already fetches; a larger fleet uses the
  full list.

## Resolved open questions

- Do not group the card's rows by check group: this spec only changes the row count; grouping is a separate change. (autopilot: recommended answer)
- The maximum is 100, what the page already fetches; a larger fleet uses the full list. (autopilot: recommended answer)
