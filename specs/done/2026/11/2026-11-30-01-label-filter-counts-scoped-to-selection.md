---
model: sonnet
effort: medium
---

# Label filter counts ignore the current selection on the checks list

GitHub Issue: https://github.com/fclairamb/solidping-business/issues/125

## Source

In-app report by the maintainer (v0.59.0, checks list with `?labels=env:prod`): when the
Labels filter lists label keys, then the values of a key, each entry should show how many
checks it would match **within the current selection**. Today the number next to each entry
is the count over the whole organization, so it says nothing about what picking it would
leave on screen.

## Problem

- The picker (`web/dash0/src/components/shared/label-filter.tsx`, `KeyStep` ~line 230 and
  `ValueStep` ~line 318) renders `s.count` from `useLabelSuggestions`
  (`web/dash0/src/api/hooks.ts:1161`), which calls `GET /api/v1/orgs/:org/labels` with only
  `key`, `q` and `limit`.
- The handler (`server/internal/handlers/labels/handler.go:34`) and service
  (`server/internal/handlers/labels/service.go:38`) pass nothing else to
  `ListDistinctLabelKeys` / `ListDistinctLabelValues`
  (`server/internal/db/postgres/postgres.go:2884`, `:2923`, and the SQLite twins), which
  compute `COUNT(DISTINCT cl.check_uid)` over every check of the organization.
- So with `?labels=env:prod&status=down`, the `team` key shows how many checks in the whole
  org carry `team`, not how many down prod checks do. The report is right; it applies to both
  steps (keys and values).

The frontend cannot compute the counts itself: the checks list is paginated
(`useInfiniteChecks`), so it never holds the full matching set.

## Why a spec

- Changed API endpoint: `GET /api/v1/orgs/:org/labels` gains filter parameters (OpenAPI and
  API docs change).
- DB layer change on both drivers (Postgres and SQLite), touching more than ~4 files.

## Proposal

1. **API.** `GET /api/v1/orgs/:org/labels` accepts the same filter parameters as the checks
   list (`GET /api/v1/orgs/:org/checks`): `labels` (`k1:v1,k2:v2`), `status`, `type`,
   `group` / `checkGroupUid` (whatever the checks list takes, including `none`), `internal`,
   and the free-text `q` of the checks list under a distinct name (`checkQuery`, since `q` is
   already the key/value prefix here). All optional; with none of them the behaviour and the
   counts are exactly today's.
2. **DB.** `ListDistinctLabelKeys` / `ListDistinctLabelValues` take a
   `models.ListChecksFilter` (only its filter fields: Labels, CheckGroupUID, Query, Types,
   Internal, Statuses) and restrict `check_labels.check_uid` to the checks matching it. Reuse
   the WHERE-building of the checks list query (extract a helper if it is inline) so the two
   can never disagree; join `checks` and exclude soft-deleted checks. In the value step, drop
   the filter on the key being listed (`labels` minus `activeKey`) so the counts answer "how
   many would match if I picked this value". Keys already filtered on keep their count.
3. **Frontend.** `LabelFilter` receives the current filter state from
   `checks.index.tsx` (status, type, group, internal, search, labels) and `useLabelSuggestions`
   forwards it; the query key includes it so counts refresh when another facet changes.
   Entries whose count is 0 in the current selection follow the open question below.
4. **Tests.**
   - Go: handler/service test on both drivers: two labels, checks split across status and
     label combinations, assert counts with and without each filter, and that no filter gives
     the org-wide counts.
   - Playwright (`e2e/check-label-filter.spec.ts`): with `?labels=env:prod` set, open the
     picker, choose a second key, and assert the count next to a value equals the number of
     prod checks carrying it, not the org-wide number.
5. **Docs.** OpenAPI for the labels endpoint, and the API docs page if the endpoint is listed
   there.

## Open questions

1. **Entries with a count of 0 in the current selection: hide them, or show them dimmed?**
   Recommended: hide them in both steps (picking one would only empty the list), except a key
   already in the filter, which keeps showing as disabled with its "already filtering" hint.
   Trade-off: hiding makes a label "disappear" when another facet is set, which can surprise;
   dimming keeps the list stable but lists dead ends.

## Resolved open questions

1. Hide entries whose count is 0 in the current selection, in both steps (keys and values),
   except a key already in the filter, which keeps showing as disabled with its "already
   filtering" hint. (autopilot: recommended answer)

## Closing the issue

This spec closes fclairamb/solidping-business#125. The implementing PR body **must** carry
`Closes fclairamb/solidping-business#125` so the squash-merge closes it. When the spec is
archived to `specs/done/`, verify the issue is closed and, if the merge did not close it,
close it by hand:

    gh issue close 125 --repo fclairamb/solidping-business --comment "Implemented by <PR or commit>; spec: <archived spec path>"
