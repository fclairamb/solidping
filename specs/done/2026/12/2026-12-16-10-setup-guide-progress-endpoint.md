---
model: fable
effort: high
pr: setup-guide
automerge: false
---

# One endpoint says how far an organization is through the getting-started guide

GitHub Issue: https://github.com/fclairamb/solidping/issues/1516 (part 1 of 3)

Followed by `2026-12-16-11-setup-guide-sidebar-entry.md` in the same PR, then by
`2026-12-16-23-setup-guide-first-step-own-target.md` in a PR of its own (it waits for the sample
marker of `2026-12-16-21`, issue #1513).

## Source

A German video tutorial of SolidPing (recorded on v0.43, read from auto-translated captions) gives
the getting-started card one sentence, "this here is a setup guide, which I'll just click away for
now", and closes it. Everything the card could have walked the author through is then found by hand,
and the notification setup is never finished in the video.

The issue lists three ideas. Where each one stands today:

| Idea of the issue | Today |
|---|---|
| Keep a small "Setup 1/4" entry to reopen a dismissed guide | Missing. The only way back is a card in Account › Profile. Spec `-11`. |
| Mark steps as done from what the user actually did | Done since spec 2026-08-28-17: every step is derived from real resources, nothing is stored per step. Kept, and moved server-side here. |
| Make the first step one action on the user's own target | Missing on a fresh self-hosted install: the seeded sample checks tick step 1. Spec `-23`. |

This spec changes nothing a user can see. It is the base the two others stand on.

## Problem

The guide's progress is computed in the browser, in `web/dash0/src/lib/onboarding-checklist.ts`
(`deriveOnboardingSteps`), from six requests fired by
`web/dash0/src/components/dashboard/onboarding-checklist.tsx`: the check counters, then the full lists
of integrations, report schedules, status pages, members and invitations.

- It only runs on the dashboard, and it is switched off on purpose once the card is dismissed ("once
  dismissed, the card costs zero requests"). A sidebar entry that shows "2/5" on every page
  (spec `-11`) cannot afford five list requests per page for every user who minimized the card.
- Spec `-23` changes what "has a check" means (a check of the user's own, not a seeded sample). That
  is one more rule, and it belongs with the others in one place that the card and the sidebar both
  read.
- The rule "which integration types can notify" lives twice: `CAPABILITIES` in
  `web/dash0/src/api/hooks.ts` and `models.CapabilitiesFor` on the server. The guide reads the copy.

## Proposal

### API

1. `GET /api/v1/orgs/:org/onboarding`, for any member of the organization (viewer included: it is a
   read). Registered with `orgGroup("/orgs/:org/onboarding")` in `server/internal/app/server.go`.
2. Response:

   ```json
   {
     "steps": [
       { "id": "check", "done": true },
       { "id": "alerts", "done": false },
       { "id": "report", "done": false },
       { "id": "statusPage", "done": true },
       { "id": "team", "done": false }
     ],
     "doneCount": 2,
     "totalCount": 5
   }
   ```

   `steps` is in display order. The ids are the ones dash0 already uses (`OnboardingStepId`).
3. Rules, the same as `deriveOnboardingSteps` today, so that nothing moves for the user:
   - `check`: the organization has at least one check, counted like `total` of the stats endpoint
     (not deleted, not internal). Spec `-23` narrows it to the user's own checks.
   - `alerts`: at least one **enabled** integration whose type can notify
     (`models.CapabilitiesFor(type).CanNotify`). A Freebox or Kubernetes data source does not count.
   - `report`: at least one **enabled** report schedule.
   - `statusPage`: at least one status page.
   - `team`: more than one member, or at least one pending invitation. Invitations are only counted
     when the caller is admin or above (`MemberRole.AtLeast`), as today, where a plain member cannot
     list them: a non-admin must not learn that an invitation exists. Expired invitations do not count
     (`ListStateEntries` already drops them).
4. New package `server/internal/handlers/onboarding` (`handler.go`, `service.go`), with the usual
   split: the handler does HTTP, the service returns the steps. It reads through `db.Service`:
   `ListChecks` with `Limit: 1` for the total, `ListChannels`, `ListReportSchedules`,
   `ListStatusPages`, `CountMembersForOrg`, `ListStateEntries` with the invitation key prefix. Depend on
   a narrow interface, not on the `auth` service. Where a list is read only to know whether it is
   empty, prefer an existing count or a `Limit: 1` over loading every row.
5. No server-side cache: these are a handful of indexed lookups, and dash0 keeps the answer for a
   minute. Errors use the standard shape; an unknown organization answers like every other
   `/orgs/:org` route.
6. Document it: `server/internal/app/openapi/openapi.yaml` (operationId `getOnboardingProgress`, tag
   of the organization routes) and `wiki/api-specification/orgs.md`. The step ids are an open list:
   say that a client must ignore an id it does not know.

### dash0

7. `useOnboardingProgress(org, { enabled })` in `web/dash0/src/api/hooks.ts`: query key
   `["onboarding-progress", org]`, `staleTime` 60 s (the existing `ONBOARDING_STALE_MS`).
8. `OnboardingChecklist` reads the steps from it and no longer calls `useReportSchedules`,
   `useStatusPages`, `useMembers` and `useInvitations`. It keeps `useIntegrations`, enabled only while
   the card is on screen, because the "Send me a test alert" button needs the email integration
   (`pickTestAlertIntegration`).
9. `web/dash0/src/lib/onboarding-checklist.ts`: remove `deriveOnboardingSteps`,
   `hasNotifiableIntegration` and `hasEnabledReportSchedule` (the rules now live on the server) with
   their unit tests. Keep `ONBOARDING_STEP_IDS` as the list of ids the card knows how to render (icon,
   texts, link): a step id the server sends that is not in it is dropped, and the count shown is the
   count of the rendered steps.
10. A step must flip as soon as the user does the thing, as it does today. Invalidate
    `["onboarding-progress", org]` from the mutations that can change a step: `useCreateCheck`,
    `useDeleteCheck`, `useCreateIntegration`, `useUpdateIntegration`, `useDeleteIntegration`,
    `useCreateReportSchedule`, `useUpdateReportSchedule`, `useDeleteReportSchedule`,
    `useCreateStatusPage`, `useDeleteStatusPage`, `useCreateInvitation`, `useRevokeInvitation`,
    `useRemoveMember`. Also add it to the `checks` roots of `DEFAULT_QUERY_ROOTS` in
    `web/dash0/src/contexts/LiveEventsContext.tsx`, next to `check-stats`, so a check created from
    another tab or through the API ticks the step.
11. Keep the two behaviours the current code documents:
    - the card that was on screen when the last step completed stays, with its "You're all set" strip,
      until the user leaves the dashboard or reloads. It writes the dismissal at once and is not shown
      on a later visit. Today this works because the list queries keep their cached data after being
      disabled; with one query, keep the last steps in the same way and say so in a comment;
    - a dismissed card costs nothing: the progress query is disabled while the dismissal is set (spec
      `-11` then decides when the sidebar needs it).
12. The design reference section "Onboarding checklist"
    (`web/dash0/src/routes/orgs/$org/design-reference.tsx`) renders `OnboardingChecklistCard` from
    fixture props and does not change.

## Tests

- `server/internal/handlers/onboarding`: table-driven, on SQLite, one case per rule and its negative:
  no check / one check / only an internal check; a disabled notifiable integration, an enabled data
  source only, an enabled notifiable one; a disabled and an enabled report schedule; a status page; a
  single member, two members, one member plus a pending invitation as admin, the same as a plain member
  (must be `false`), one member plus an expired invitation. `doneCount` and `totalCount` match `steps`.
- Handler: 200 for a viewer, 401 without a session, the standard answer for an organization the caller
  is not a member of.
- `web/dash0/src/lib/onboarding-checklist.test.ts`: drop the derivation cases, keep the visibility
  ones, add "an unknown step id is dropped and not counted".
- `web/dash0/e2e/onboarding-checklist.spec.ts` and `web/dash0/e2e/magic-wand.spec.ts` pass unchanged:
  they are the proof that nothing moved for the user (the wand specs assert that a step flips right
  after the resource is created).

## To verify

- Which role each of the five list endpoints requires today, to confirm that a viewer currently sees
  the same steps the new endpoint returns to them.
- Whether `ListChecks` with `Limit: 1` returns the same total as the stats endpoint for an organization
  with internal checks. If not, reuse the stats counting code.
- The exact constant for the invitation key prefix (`inviteKeyPrefix` in
  `server/internal/handlers/auth/service.go`): move it to a place both packages can import instead of
  copying the string.

## Not in scope

- Any visible change to the card, the sidebar or the texts (specs `-11` and `-23`).
- The SDKs and the Terraform provider: the route is generated into the SDK operation tables at their
  next SolidPing bump, and needs no hand-written resource.
