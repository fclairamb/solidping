---
model: opus
effort: high
pr: own
automerge: false
---

# The dashboard shows discovery from checks: the setting on a check, its suggestions, and checks gone from their source

GitHub Issue: https://github.com/fclairamb/solidping/issues/1588

Depends on `specs/todos/2026-12-19-02-check-listings-as-worker-tasks.md` (spec A) and `specs/todos/2026-12-19-03-discovery-reconciles-promoted-checks.md` (spec B), both merged first.

## Source

Florent (#1588, design review of 2026-12-17 to 2026-12-19). Third of three specs for the issue, and the one that closes it. Specs A and B give the backend and its API. Until this spec ships, discovery from a check is usable through the API only.

Florent reviewed five mock-ups during the design (check form, Discovery page, suggestions of a check, page of a source check, page of a promoted check). They are not in the repository: this spec describes each screen in words, and the design reference page decides the primitives.

## Problem

- An admin cannot turn discovery on for a check from the dashboard: the `discovery` config key of spec A has no control.
- The Discovery page (`web/dash0/src/routes/orgs/$org/organization.discovery.index.tsx`) lists scans only. Suggestions found by a check have no scan, so nothing leads to them.
- The grouped view of a scan (`organization.discovery.$jobUid.index.tsx`) shows no state (new, promoted, gone, dismissed), no relation to a source, and cannot restore a dismissed row.
- A check page says nothing about where the check came from, whether its source still lists it, or what discovery changed on it.

## Why a spec

Five screens, one new route, new strings in every locale, and the docs of a feature that spans three specs.

## Decisions

Assumed, from the recommendations of the review. Overrule them in the review of this spec, not during the implementation.

| # | Assumption |
|---|---|
| A2 | Only an admin changes the discovery setting of a check. A user sees it read-only. |
| A7 | Nobody is notified when new things appear: counts on the pages only. |
| A8 | The relation to the source is shown on each suggestion, and an admin can turn "depends on the source" into "autonomous" at promotion. |
| C1 | The suggestions of a check reuse the grouped table of a scan. They do not get a second table design. |

## Proposal

Read `web/dash0/AGENTS.md` and the design reference (`web/dash0/src/routes/orgs/$org/design-reference.tsx`) first. Reuse its primitives, and add to it any pattern these pages introduce, in the same PR. Every page works on mobile: the tables become cards under the breakpoint, as the Discovery pages do today.

### 1. Check form: a Discovery section

Where: `web/dash0/src/components/shared/check-form.tsx`, for a check whose type has `supportsDiscovery` (`GET /api/v1/check-types`). The section sits after the target fields, like the tunnel selector (`components/checks/form/tunnel-select.tsx`), which is the precedent for a control gated on a type flag.

- A toggle, "Suggest checks for what this check finds", with an "Admins only" badge.
- A hint under it, per type. For Docker: the check also lists the containers of this Docker endpoint and suggests checks for them in Discovery; nothing is created by itself, an admin promotes a suggestion, and a promoted check depends on this one.
- With the toggle on, two fields side by side:
  - "List every": a select with 5 minutes, 15 minutes, 1 hour, 6 hours, 24 hours. It writes `discovery.period`.
  - "Gone after": a number from 1 to 30, with the suffix "listings without it". It writes `discovery.goneAfter`. Its default is `defaultGoneAfter` of the type.
- A hint that gives the resulting time: "A container absent from 2 listings in a row, 30 minutes here, is flagged gone. Raise it for things that come and go."
- A line that says where the check runs and, for a private location, whether an agent of that location reports the capability `check-discovery`. When none does, a warning: the check will not list until an agent is upgraded or allowed.
- A caller below admin sees the section read-only. The form sends the stored `discovery` value back unchanged, so the save is not refused by the gate of spec A.

### 2. Discovery page: a "From checks" list

Where: `organization.discovery.index.tsx`, a card above the Scans card that exists. Data: `GET /discovery/sources`.

- Columns: Check, Runs from, Last listing, New, Promoted, Gone. One line per check and region.
- "Last listing" is the relative time of `lastSucceededAt`, with the count of things, for example "11 min ago, 16 containers".
- States on a line: "Not listing" with the reason (`no_capable_worker`, `list_failed`, `inventory_full`, in words), and "Incomplete" when the last listing was partial.
- A line opens the suggestions of that check (3).
- Empty state: one sentence that says discovery is turned on in the form of a check, with a link to the docs.

### 3. Suggestions of a check (new route)

Route: `/orgs/$org/organization/discovery/checks/$checkUid`, next to the page of a scan and built from the same grouped table. Extract the table of `organization.discovery.$jobUid.index.tsx` into a component both pages use. Data: `GET /discovery/checks?sourceCheckUid=...&state=...`.

- Header: the source check with its type, where it runs, the last listing, "Discover now" (`POST /checks/{checkUid}/discovery/run`) and "Open check".
- Tabs: New, Promoted, Gone, Dismissed, each with its count.
- Rows: grouped by thing (a container), one row per suggested check, with a checkbox, the name, the type, and the relation to the source: "Depends on the source" by default, with a control to promote it as "Autonomous".
- Actions: "Promote selected"; "Dismiss" on a row or a group; "Restore" in the Dismissed tab (`POST /discovery/checks/{uid}/restore`).
- "Discover now" shows that a listing started, then refreshes when the state row changes. When the answer is `listing_active`, it says a listing is already running.
- The page of a scan gains the same Dismissed tab and Restore, since spec A makes a dismissal a state for scan rows too.

### 4. Page of a source check

Where: `checks.$checkUid.index.tsx`, for a check with discovery on. Data: `GET /discovery/sources?checkUid=...`.

- A Discovery card: last listing, the counts of listed, new, promoted and gone, the last error if any, a link to the suggestions (3), and "Discover now" for an admin.
- "Checks that depend on this one": the promoted checks with their status, and "Gone since" on the ones the source no longer lists. The dependency tree already shows them under the source.

### 5. Page of a promoted check

Where: `checks.$checkUid.index.tsx`, for a check whose API response has the `discovery` object of spec B.

- A Discovery card: "Found by" with a link to the source check, the relation, "Last seen", and whether discovery keeps the check in step. When `handEdited` is not empty: "Not updated by discovery: name was changed by hand". When `reconcileError` is set: the message.
- A "Gone from source" banner when `goneAt` is set: the source, since when, and after how many listings. It says the check keeps running and that the notice goes away if the thing comes back. Two actions: "Pause" and "Delete check", each with the confirmation those actions already have.

### 6. Checks list and history

- Checks list (`checks.index.tsx`): a "Gone from source" badge on a row, and a filter that sends `goneFromSource=true`.
- History of a check (`checks.$checkUid.history.tsx`): a version whose origin is `system` and whose reason starts with `discovery:` is shown as made by Discovery, with the reason.

### 7. Strings and tests

- Every string through the translation layer, added to each locale of `web/dash0/src/locales/` (the parity tests fail otherwise).
- Playwright specs in `web/dash0/e2e/`, with the fixed test-mode credentials and a side-car server (`wiki/testing/local-e2e.md`). "Discover now" spares them the wait of a period. They need a discoverer that runs without Docker: the `sleep` check with `discoverCount`, which spec A provides for that. Do not mock the API.

### 8. Docs

All in `web/docs/`, with `Since v<the version that ships it>` on each new section, and images compressed under the limits (`make lint-docs-media`):

- `docs/features/discovery.md`: complete the "From a check" section of specs A and B with the screens: turning it on, reading the "From checks" list, promoting with a relation, dismissing and restoring, the "Gone from source" banner and `Gone after`.
- `docs/features/private-locations.md`: the line of the check form about agents that report check discovery, and the location-with-two-agents limit of a local socket.
- A screenshot of the check form section and one of the suggestions page, taken from the product.
- Translations follow the workflow of `web/docs/i18n/README.md`.

## Out of scope

- Any change to the API of specs A and B. A gap found while building a screen goes back to those specs as a fix, not as a dashboard workaround.
- Notifications (A7).
- Screens for scan types as checks (backlog spec).

## Tests

Playwright, one spec file per screen where it makes sense:

- **Form.** An admin turns discovery on, sets the period and "Gone after", saves, reloads: the values are there and the check config holds them. The hint gives the right time for two combinations. A type without `supportsDiscovery` shows no section (positive control: Docker shows it).
- **Gate.** A user sees the section read-only and can save another field of the check: the setting is unchanged and the save is not refused.
- **From checks.** After "Discover now", the check appears in the list with its counts, and the line opens its suggestions. With no source: the empty state.
- **Suggestions.** Promoting a suggestion with the default relation creates a check that depends on the source. Promoting as autonomous creates none. Dismiss moves a row to Dismissed, and it stays there after another listing. Restore brings it back.
- **Source page.** The card shows the counts, and the dependents list holds the promoted check.
- **Promoted page.** "Found by" links to the source. With the thing gone: the banner, and the badge and filter in the checks list. With the thing back: no banner (the absence has its positive control in the same test).
- **Hand edit.** After a rename of the check by hand and a rename at the source, the card says the name is not updated.
- **Mobile.** The "From checks" list and the suggestions page at a phone width: no horizontal scroll, actions reachable.
- **CSP.** No violation on the new pages (as `status-page-appearance.spec.ts` asserts for its own).

## Open questions

1. **Where "Discover now" lives.** Recommended: on the suggestions page and on the Discovery card of the source check. Alternative: also on each line of the "From checks" list, which adds an action column to a list that is otherwise read-only.
2. **The relation control.** Recommended: a small select on each suggestion row, default "Depends on the source". Alternative: one choice for the whole promotion in the promote dialog, simpler but coarser.

## Resolved open questions

1. "Discover now" lives on the suggestions page and on the Discovery card of the source check only. (autopilot: recommended answer)
2. The relation control is a small select on each suggestion row, default "Depends on the source". (autopilot: recommended answer)

## Closing the issue

This spec closes #1588. The implementing PR body **must** carry one `Closes #1588` line so the squash-merge closes it. When the spec is archived to `specs/done/`, verify the issue is closed and, if the merge did not close it, close it by hand:

    gh issue close 1588 --comment "Implemented by <PR or commit>; specs: <archived spec paths of A, B and C>"
