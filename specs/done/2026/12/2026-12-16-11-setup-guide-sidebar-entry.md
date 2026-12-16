---
model: fable
effort: high
pr: setup-guide
automerge: false
---

# A closed getting-started guide stays one click away, in the sidebar

GitHub Issue: https://github.com/fclairamb/solidping/issues/1516 (part 2 of 3)

Depends on `specs/todos/2026-12-16-10-setup-guide-progress-endpoint.md` (same PR).

## Source

A German video tutorial of SolidPing (recorded on v0.43, read from auto-translated captions): "this
here is a setup guide, which I'll just click away for now". The author never comes back to it, and
the notification setup is never finished in the video. The issue's first idea: when dismissed, keep a
small "Setup 1/4" entry to reopen it.

Done when a user who closed the card can see, from any page of the dashboard, that the guide still
exists and how far along they are, reopens it in one click, and can still get rid of it for good.

## Problem

- The "X" of the card (`data-testid="onboarding-dismiss"` in
  `web/dash0/src/components/dashboard/onboarding-checklist.tsx`) writes `{ dismissedAt }` under the
  ui-state key `onboarding.<org>` and the card is gone from every device.
- The only way back is the "Getting started checklist" card of Account › Profile
  (`OnboardingChecklistPreference` in `web/dash0/src/routes/orgs/$org/account.profile.tsx`). The one
  sentence that says so (`dashboard:onboarding.reenableHint`, "Hidden it by mistake? Bring it back
  from Account → Profile.") is printed on the card, so it disappears with it.
- The card only exists on the dashboard home. Someone who leaves it open and tours the other pages,
  as the tutorial does, has no trace of it either.
- Closing is one click and feels like "later". What it does is "never".

## Proposal

dash0 only. The server keeps storing the ui-state value as an opaque JSON object
(`server/internal/handlers/uistate`): no server change beyond spec `-10`.

### States

The value under `onboarding.<org>` becomes `{ minimizedAt?: string, dismissedAt?: string }`.
`dismissedAt` keeps exactly the meaning it has today, so nothing changes for a user who already hid
the guide.

| Stored value | Guide complete | Card on the dashboard | Sidebar entry |
|---|---|---|---|
| nothing | no | shown | shown |
| `minimizedAt` | no | hidden | shown |
| `dismissedAt` (with or without `minimizedAt`) | either | hidden | hidden |
| nothing or `minimizedAt` | yes | writes `dismissedAt` (as today); a card already on screen stays until the user leaves, with "You're all set" | hidden |

Put this table in one pure function in `web/dash0/src/lib/onboarding-checklist.ts` (it replaces
`isChecklistVisible`), e.g. `guideSurfaces({ stateLoaded, state, steps, totalChecks, sessionMinimized,
keptForThisVisit }) → { card: boolean, sidebarEntry: boolean }`, used by the card and by the sidebar,
and unit-test every row. As today, nothing is shown before the ui-state answer is known (no flash),
and nothing before the organization has a check (the empty-state hero owns that moment).

### Sidebar entry

1. New component `web/dash0/src/components/layout/setup-guide-link.tsx`, modelled on
   `github-star-link.tsx`: one `SidebarMenuItem` with a `SidebarMenuButton size="sm"`, the `Rocket`
   icon the card uses, the label, and a `SidebarMenuBadge` with the progress, e.g. "2/5".
   `data-testid="sidebar-setup-guide"`, and `data-testid="sidebar-setup-guide-progress"` on the badge.
2. Place it first in the `SidebarFooter` of `web/dash0/src/components/layout/AppSidebar.tsx`, above the
   language / theme row. The footer does not scroll with the menu, so the entry is always on screen,
   and it is not one more page in the navigation groups (issue #1515 is about their length).
3. The label is the card's title, word for word, in every locale ("Getting started", "Erste Schritte",
   ...): one thing, one name. Either reuse `dashboard:onboarding.title` or add `nav:gettingStarted` with
   a test that the two are equal in every locale.
4. Accessible name and tooltip (the tooltip is what a sidebar collapsed to icons shows): "Getting
   started: 2 of 5 done", built from the existing `dashboard:onboarding.progress`.
5. Click:
   - if the stored value has `minimizedAt`, clear it (delete the ui-state entry; update the query cache
     first so the card appears without waiting for the request);
   - navigate to `/orgs/$org` with the hash `getting-started`;
   - on a phone, close the sidebar sheet (`setOpenMobile(false)`).
6. The card gets `id="getting-started"`. When the dashboard is opened with that hash, the card
   scrolls into view (`scrollIntoView({ block: "center" })`, no smooth scrolling under
   `prefers-reduced-motion`) and its title receives focus (`tabIndex={-1}`), so a keyboard or
   screen-reader user lands on it too. If the entry is clicked while the card is already on screen,
   the same scroll and focus happen.
7. Data: the entry reads `useUiState(onboardingUiStateKey(org))` and, only while that value has no
   `dismissedAt`, `useOnboardingProgress(org)` (spec `-10`). A user who hid the guide for good costs
   one small ui-state read per session and no progress request. Share one hook, e.g.
   `useSetupGuide(org)` in `web/dash0/src/lib/` or next to the card, between the card and the entry,
   so the two can never disagree; the "write `dismissedAt` when everything is done" effect moves into
   it, which makes it run from any page and not only from the dashboard.
8. Same audience as the card. See "Open questions" for viewers.

### Card

9. The "X" minimizes instead of hiding: it writes `{ minimizedAt: <now> }`. Keep the test id
   `onboarding-dismiss`; its accessible name becomes "Minimize to the sidebar"
   (`dashboard:onboarding.minimize`, replacing `onboarding.dismiss`).
10. Right after minimizing, a toast (sonner) says where it went: "Getting started is now in the
    sidebar." with one action, "Don't show it again", which writes `{ dismissedAt: <now> }`. On a
    phone the sidebar is closed, so the wording must stay true there ("in the menu" if a single
    sentence cannot cover both).
11. Replace the `reenableHint` paragraph at the bottom of the card with a quiet text button, "Don't
    show this again" (`data-testid="onboarding-hide-forever"`, `variant="link"` or `ghost`, muted). It
    writes `{ dismissedAt: <now> }`, the card and the sidebar entry disappear, and a toast confirms:
    "Getting started is hidden. Bring it back from Account › Profile.", with an action that opens
    `/orgs/$org/account/profile`.
12. Completion is unchanged: when the last step is done the guide writes `dismissedAt` by itself and
    the "You're all set" strip says it will not come back on its own. Because that is `dismissedAt`,
    the sidebar entry does not come back either if a step is later undone (a deleted status page).
13. The GitHub star prompt keeps its rule: never next to the card. A minimized card is not on screen,
    so the prompt may show, as it does today after a dismissal.

### Other ways back

14. Account › Profile keeps its card and its button (delete the ui-state entry: the card is expanded
    again and the entry is back). Update `account:onboardingChecklist.subtitle` and `.body` to say
    that the guide can also be minimized to the sidebar, and that this button is for a guide hidden
    for good.
15. Command menu (`web/dash0/src/components/CommandMenu.tsx`): a "Getting started" entry
    (`testId: "command-menu-getting-started"`, keywords "setup guide checklist onboarding") that does
    what the sidebar entry does, and also clears `dismissedAt`. It is offered whenever the organization
    has a check, even after the guide was hidden or completed: searching for it is an explicit ask.

### Measuring

16. `captureEvent` (`web/dash0/src/lib/analytics.ts`), no personal or customer data in the
    properties: `onboarding_minimized { done, total }`, `onboarding_hidden { done, total, source:
    "card" | "toast" }`, `onboarding_reopened { done, total, source: "sidebar" | "command" |
    "account" }`. This is how we learn whether the entry is used.

### Texts, reference, docs

17. Every new or changed string exists in every locale of `web/dash0/src/locales/` at the time of
    implementation (en, fr, de, es, zh, pt-BR, pt-PT, plus any locale merged since). German uses the
    Sie-form. Remove the keys that are no longer used (`onboarding.dismiss`, `onboarding.reenableHint`).
18. Design reference (`web/dash0/src/routes/orgs/$org/design-reference.tsx`), section "Onboarding
    checklist": show the card with its new footer button, and the sidebar entry (label, badge, the
    collapsed tooltip), with their import lines.
19. Docs: `web/docs/docs/tour.mdx`, section "From `docker run` to the first result": two or three
    sentences on the getting-started guide (what it lists, that closing it keeps it in the sidebar,
    that "Don't show this again" hides it and Account › Profile brings it back), with the "Since"
    version of the release that ships it and one compressed screenshot of the sidebar entry
    (`web/docs/static/`, `make lint-docs-media`). Mirror it in the translated copies under
    `web/docs/i18n/` as that folder's README asks.

## Tests

- Unit, `web/dash0/src/lib/onboarding-checklist.test.ts`: every row of the state table; not loaded
  yet shows nothing; zero checks shows nothing; a legacy `{ dismissedAt }` value shows nothing.
- Unit, component test of the sidebar entry: label, "2/5" badge, accessible name; renders nothing with
  `dismissedAt`; no progress request is made with `dismissedAt` (assert on the query, with a positive
  control where it is made).
- Locale tests: the entry label equals the card title in every locale; locale parity and
  untranslated-value tests pass.
- Playwright, `web/dash0/e2e/onboarding-checklist.spec.ts`. Rewrite "dismissing survives a full reload,
  follows the user to another browser session, and is undone from the account page" as:
  1. fresh organization with one check: the card and the sidebar entry are both visible, the entry
     reads "1/5";
  2. open the checks page: the entry is still there (positive control that the page rendered);
  3. back on the dashboard, click the "X": the card is gone, the toast names the sidebar, the entry
     is still there; reload, and a second browser context with the same user: same result;
  4. click the entry from the checks page: the dashboard opens, the card is visible and focused;
  5. create a notification channel through the API: the entry reads "2/5" without a reload;
  6. click "Don't show this again": card and entry are gone, after a reload too;
  7. Account › Profile, "Show the checklist": both are back.
  Add: the toast action "Don't show it again" hides both; the command menu entry reopens a hidden
  guide; a stored legacy `{ dismissedAt }` shows neither card nor entry.
- Playwright at 390 px wide: the entry is in the sidebar sheet, tapping it closes the sheet and shows
  the card; the card's footer button and the toast do not overflow.
- `web/dash0/e2e/github-star.spec.ts` still passes (the prompt and the card are never together).
- Screenshots for the PR, before and after: the dashboard with the card, the dashboard after the "X"
  (sidebar entry visible), the sidebar collapsed to icons with the tooltip, and the phone sheet.

## To verify

- Watch the video at the timestamp of the issue (1:55) before finalizing the copy: the captions are
  auto-translated, and the exact card shown (progress, next step) was not checked on screen.
- How `SidebarFooter` behaves when the sidebar is collapsed to icons: the entry must stay a single
  icon with a tooltip and must not show a clipped badge.
- Whether deleting the ui-state entry or writing `{}` is the better "expanded" state for the cache
  update (`useDeleteUiState` exists; `useUiState` treats 404 as `null`).
- TanStack Router's handling of `hash` on `navigate` when the target route is already active.

## Open questions

- Users who dismissed the card before this release: do they get the sidebar entry? Recommended: no.
  Their stored `{ dismissedAt }` keeps meaning "hidden", exactly as they left it; only an "X" clicked
  after the upgrade minimizes. The command menu and Account › Profile bring it back. The alternative
  (treat every old dismissal as minimized) would resurface the guide for the people this issue is
  about, but also for everyone who closed it on purpose months ago.
- Should the entry also show while the card is open? Recommended: yes. It is the same rule on every
  page (shown until the guide is complete or hidden), it does not blink when moving between the
  dashboard and the other pages, and it is the way back to the guide from a page that is not the
  dashboard.
- Viewers cannot do any of the five steps. Recommended: show neither the card nor the entry to a
  member whose role is `viewer` (today the card is shown to them). Small, but it is a behaviour
  change, so it is listed here.

## Resolved open questions

- Users who dismissed the card before this release do not get the sidebar entry: their stored `{ dismissedAt }` keeps meaning "hidden". (autopilot: recommended answer)
- The entry also shows while the card is open, on every page, until the guide is complete or hidden. (autopilot: recommended answer)
- Members whose role is `viewer` see neither the card nor the entry. (autopilot: recommended answer)

## Not in scope

- What the steps are and how the first one works (spec `2026-12-16-23`).
- The length and grouping of the navigation (issue #1515).
- A tour that highlights parts of the interface. The guide stays a checklist.
