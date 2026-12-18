---
model: sonnet
effort: medium
pr: dashboard-checks-list
---

# Recent activity and "My on-call" sit under a checks list that no longer ends

GitHub Issue: https://github.com/fclairamb/solidping/issues/1556

Part 2 of three (see the table in `2026-12-18-10-dashboard-checks-list-full-and-server-ordered.md`).
**Implement part 1 first**: this spec only makes sense once the checks list is endless.

## Problem

The dashboard renders, in this order: the status banner, the KPI tiles, the one-time prompts, the
active incidents, the checks card, "Recent activity", then "My on-call"
(`web/dash0/src/components/dashboard/dashboard-page.tsx:583-628`).

With part 1 the checks card lists every check and loads more as the user scrolls. Whatever sits
under it is reached only after scrolling past every check of the organization:

- "Recent activity" (`RecentActivityList`, `dashboard-page.tsx:1197`) shows the last 8 events and a
  link to the Events page. The Events page is already in the sidebar
  (`web/dash0/src/components/layout/AppSidebar.tsx:110`) and in the command menu.
- "My on-call" (`MyOnCallWidget`, `web/dash0/src/components/dashboard/my-on-call.tsx`) tells the
  user they are on call. It renders nothing for everyone else.

The maintainer's decision (2026-12-17): the activity leaves the dashboard. On the issue the reporter
said the activity "is fine", which is no objection to it, not a request to keep it.

## Proposal

1. Remove "Recent activity" from the dashboard: the `RecentActivityList` component, its skeleton
   (`dashboard-activity-skeleton`), the `useEvents` query (`dashboard-page.tsx:254`), the `events`
   live subscription and `eventsLive` (they only served this card), `EVENT_POLL_MS`, and the
   `recentActivity.*` keys of every `web/dash0/src/locales/*/dashboard.json`.
2. Keep `EventLogTable`: the Events page uses it (`web/dash0/src/routes/orgs/$org/events.tsx`).
   Remove its `embedded` variant, and its entry in the design reference, only if nothing else uses
   it after step 1.
3. Move `MyOnCallWidget` above the checks card, right after the active incidents. Being on call is
   something to know before reading a list.
4. The page order becomes: banner, tiles, prompts, active incidents, my on-call, checks.
5. Docs: `web/docs/docs/features/dashboard.md` no longer lists "the recent activity" in its first
   paragraph and points to the Events page for it. Changelog: follow
   `wiki/conventions/changelog.md`.

## Tests

- Playwright (`web/dash0/e2e/dashboard.spec.ts`): the dashboard has no `recent-activity-footer`
  (positive control: the checks card is rendered), and the page makes no request to the events
  endpoint. Remove or rewrite the existing assertions on the activity card.
- Playwright: for a user who is on call, the on-call widget is above the checks card (compare the
  bounding boxes); for a user who is not, nothing is rendered there.
- Unit: `locale-parity` and `untranslated-values` still pass after the keys are removed.

## Resolved open questions

1. Remove the activity from the dashboard; no side column on wide screens. (autopilot: recommended answer)
2. Keep "My on-call" on the dashboard, above the list. (autopilot: recommended answer)

## Open questions

1. **Keep the activity in a side column on wide screens instead of removing it?**
   Recommended: no. It needs a second layout for phones, where the question comes back unchanged,
   and the Events page is one click away in the sidebar. Trade-off: a user who read the last events
   on the landing page now opens another page for them.
2. **Keep "My on-call" on the dashboard at all?**
   Recommended: yes, above the list. It is one line, shown only to the person concerned.
