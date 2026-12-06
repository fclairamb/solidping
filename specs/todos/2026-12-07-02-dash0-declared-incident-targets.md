---
model: sonnet
effort: medium
---

# The dashboard's "Declare incident" form takes one target and cannot change it afterwards

GitHub Issue: https://github.com/fclairamb/solidping/issues/1272

## Source

Second half of issue #1272. Spec `2026-12-07-01` adds several targets to declared
incidents in the backend and the API. **Implement it first**: this spec only consumes its
API.

## Problem

- `web/dash0/src/routes/orgs/$org/incidents.new.tsx` and
  `web/dash0/src/lib/declare-incident.ts` offer a target of kind none, check or group:
  one at most (`DeclareTargetKind`).
- The incident page shows the single check or group of the incident row and has no way to
  change what a declared incident covers.
- A check's page lists only the incidents whose `check_uid` is that check.

## Proposal

Frontend and docs only. Read the design reference first
(`web/dash0/src/routes/orgs/$org/design-reference.tsx`) and reuse its primitives.

1. **Declare form.** Replace the target selector with two multi-selects, "Checks" and
   "Check groups", both optional, reusing the existing check and group pickers. 50 targets
   at most in total (the API's limit), with the error shown inline. `buildDeclareBody`
   sends `checks` and `checkGroups` and stops sending `check` and `checkGroup`. Remove the
   handling of the "group already has an open incident" conflict: the API no longer
   answers it.
2. **Incident page, declared incidents only.** A "Covers" block lists the targets, each a
   link to its check or group. While the incident is open and the role can write: a
   remove icon button (`Trash2`, ghost) per target and an "Add" control with the same two
   pickers, calling `POST .../targets` and `DELETE .../targets/{targetUid}`. An incident
   without target shows "No check or group".
3. **Attached incidents.** On the same page, list the automatic incidents caused by this
   one (`GET /incidents?causedByIncidentUid=`, already supported by the list filter), with their
   check, state and start. Reuse the block the incident page shows for dependency rollup
   children if there is one.
4. **Timeline.** Render `incident.targets_changed` ("Alice added API, removed Checkout").
5. **Incidents list.** A declared incident with several targets shows the first target
   and "+N" in the check column.
6. **Check page.** No change needed if it lists through `?checkUid=`: spec 01 makes that
   filter return the covering declared incidents. Verify it, and show the "Declared by a
   person" marker there too.
7. **Publish to a status page.** From a declared incident with several targets, the
   existing publish action opens the publication form with the covered targets
   preselected as components, for the page's resources that match them. A person picks
   the impacts and submits: nothing is published automatically.
8. **Hooks** in `web/dash0/src/api/hooks.ts`: `useAddIncidentTargets`,
   `useRemoveIncidentTarget`, both invalidating the incident and incidents queries.
9. **Translations** in the five locales (`web/dash0/src/locales/<lang>/incidents.json`).
   Every new input and button carries a `data-testid`. Usable on mobile.
10. **Docs**: rewrite the "Declaring an incident from the dashboard" section of
    `web/docs/docs/features/incidents.md` (several targets, changing them, what happens
    to the checks' own incidents, in user terms). `CHANGELOG.md`.

## Tests

- Extend `web/dash0/e2e/incident-declare.spec.ts` (side-car server,
  `wiki/testing/local-e2e.md`):
  - declare on two checks and a group: the incident page lists the three;
  - remove one target, add another: the list and the timeline follow;
  - a resolved declared incident shows no add or remove control (positive control: the
    open one in the same spec shows them);
  - a viewer sees the targets and no control;
  - the covered check's page lists the declared incident.
- Unit test of `buildDeclareBody` (lists, no legacy fields, empty lists omitted).
- `bun run lint`, `bun run test:unit` (locale parity), `bun run lint:e2e`,
  `bun run typecheck:e2e`.

## To verify

- Whether the incident page already renders rollup children, to reuse it for step 3.
- Which query the check page uses for its incidents (step 6).
- Whether the publication form accepts preselected components through navigation state
  or search params (step 7). If it needs more than a small change, leave step 7 out and
  say so in the PR.

## Closing the issue

The PR that delivers this spec carries `Closes #1272`. When the spec is archived, verify
the issue is closed and close it by hand if the merge did not:

    gh issue close 1272 --comment "Implemented by <PR or commit>; specs: <archived spec paths>"
