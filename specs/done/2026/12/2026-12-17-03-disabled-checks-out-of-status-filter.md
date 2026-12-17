---
model: sonnet
effort: medium
---

# Disabled checks show up under the up/down status filters of the checks list

GitHub Issue: https://github.com/fclairamb/solidping-business/issues/185

## Source

In-app report (server v0.70.0) from the checks list filtered on `?status=down`: the status
handling is confusing, a disabled check still shows up under "down" (or "up"). The reporter
suggests a "disabled" value so a disabled check is in neither bucket.

The report is right: the list mixes paused checks into the live buckets, and it disagrees with
the dashboard KPI that links to it (see below).

## Problem

- A check keeps the last `status` it had when it is disabled (`checks.status` is not reset on
  disable), and the status filter is a bare `status IN (?)` with no look at `enabled`:
  `server/internal/db/sqlite/sqlite.go:2393` and `server/internal/db/postgres/postgres.go:2410`
  (`applyChecksFilter`). So `GET /checks?status=down` returns every disabled check whose last
  status was `down`, and `?status=up` every disabled check that was up when it was paused.
- `parseStatusFilter` (`server/internal/handlers/checks/handler.go:37`) only knows
  created/up/down/validating/degraded/warning/stale: there is no way to ask for disabled checks.
- The dashboard "Down" KPI counts **enabled** checks only
  (`server/internal/handlers/checks/stats.go:134-137`, fclairamb/solidping-business#17), but its
  tile links to `/checks?status=down` (`web/dash0/src/components/dashboard/dashboard-page.tsx:518`,
  and the `checks-down` banner at line 699): the KPI says 2, the list it opens shows 2 plus every
  paused check that was down. Same mismatch for the `warning` banner.
- The list row already renders a disabled check as a grey dot
  (`web/dash0/src/components/shared/status-dot.tsx:20`), so the row says "paused" while the
  filter that brought it there says "down".
- The same parser feeds the label suggestions (`server/internal/handlers/labels/handler.go:112`,
  `server/internal/db/dbcontract/label_counts.go`), so they inherit the behaviour.

## Why a spec

- A changed API: the semantics of `?status=` on `GET /checks` (and the label suggestions), a
  new `disabled` token, and the OpenAPI description (`server/internal/app/openapi/openapi.yaml:2317`).
- A UX decision the reporter didn't settle: a `disabled` status token vs. a separate
  enabled/disabled filter.

## Proposal

1. **Backend filter.** Add `disabled` to the `?status=` tokens. In `ListChecksFilter`
   (`server/internal/db/models/check.go:933`) carry it as its own flag (e.g.
   `IncludeDisabled bool` / `StatusDisabled bool`) rather than a fake `CheckStatus` value, since
   it is not a column value. In `applyChecksFilter` (sqlite + postgres), when a status filter is
   present:
   - the live tokens (up, down, validating, warning, stale, created, degraded) match
     `enabled = TRUE AND status IN (…)`;
   - `disabled` matches `enabled = FALSE`, whatever the stored status;
   - several tokens OR together: `(enabled = TRUE AND status IN (…)) OR enabled = FALSE`.
   No status filter at all keeps today's behaviour (every check, enabled or not).
2. **Label suggestions** go through the same parser and filter, so they follow without extra work;
   check `label_counts.go` builds its filter with the new field.
3. **OpenAPI**: update the `status` parameter description of `GET /checks` (and the label
   suggestions endpoint if it documents it): list `disabled`, and say the other tokens only
   match enabled checks. Regenerate whatever the repo generates from it.
4. **Front** (`web/dash0/src/routes/orgs/$org/checks.index.tsx:217`): add `disabled` to
   `STATUS_FILTER_VALUES` (last, after `created`), with a `status.disabled` i18n key in every
   locale (English source; other locales through the repo's usual translation flow). Give the
   faceted option the grey dot of `StatusDot` with `enabled={false}`.
5. **Tests.**
   - Go, both engines: a disabled check with status `down` is not returned by `?status=down`,
     is returned by `?status=disabled` and by `?status=down,disabled`; an enabled down check is
     returned by `?status=down` only; no filter returns both. Must fail before the fix.
   - Go: `parseStatusFilter("disabled")` parses, an unknown token still 400s.
   - Playwright: on the checks list, a paused check that was down does not appear under the
     "down" facet and appears under "Disabled"; the dashboard Down KPI count equals the number
     of rows its link opens.
6. **Docs**: mention the `disabled` filter where the checks list filters are documented
   (`web/docs`), if they are.

## Open questions

1. **A `disabled` status token, or a separate enabled/disabled filter?**
   Recommended: the `disabled` token in the existing status facet, as the reporter asks. One
   facet covers "what state is this check in", and the dot already shows disabled as a state.
   Trade-off: `status=disabled` filters on `enabled`, not on the `status` column, so the API
   token does not map 1:1 to the stored field; a separate `?enabled=` filter would be purer
   but adds a second control for what users see as one question.
2. **Should the check payload's `status` read `disabled` too?**
   Recommended: no, keep `status` as the last known status and `enabled` as is. The row and the
   badge already combine them; rewriting `status` would lose the last known state and change
   the API payload for every client.

## Resolved open questions

1. Add a `disabled` token to the existing status facet (filters on `enabled = false`); no separate `?enabled=` filter. (autopilot: recommended answer)
2. Keep the check payload's `status` as the last known status; do not rewrite it to `disabled`. (autopilot: recommended answer)

## Closing the issue

This spec closes fclairamb/solidping-business#185. The implementing PR body **must** carry a
`Closes fclairamb/solidping-business#185` line. When the spec is archived to `specs/done/`,
verify the issue is closed and, if the merge did not close it, close it by hand:

    gh issue close 185 --repo fclairamb/solidping-business --comment "Implemented by <PR or commit>; spec: <archived spec path>"
