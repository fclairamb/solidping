---
model: fable
effort: high
pr: sample-checks
---

# The dashboard says which checks are samples, why one could not run, and removes them in one click

GitHub Issue: https://github.com/fclairamb/solidping/issues/1513

Third of three specs for #1513, delivered in one PR (`pr: sample-checks`). It needs the API of
`2026-12-16-21` (`sample`, `sampleState`, `?sample=`, `samples` in the stats, `PATCH sample:
false`, the test-mode endpoint). dash0 and docs only: no server change here.

## Source

The reviewer of the video tutorial behind #1513 liked the sample checks ("the dashboard is not
empty", they made the whole tour possible) but nothing on screen said they were samples: the
list shows eleven checks named "Cloudflare DNS", "GitHub", "SSL: google.com" on an instance he
had just installed, and two of them in an incident.

The issue's third idea: "Mark samples as samples in the list, with a one-click 'remove the
samples'." And the end of the first one: show a sample that cannot run as "could not run here"
with the reason.

Done when a first-time user can tell from the checks list which checks are samples, can remove
or keep them with one button, and reads "could not run here" with the error on a paused
sample, on a desktop and on a phone, in every dash0 language.

## Problem

- A sample row is rendered like any row (`CheckRow` in
  `web/dash0/src/routes/orgs/$org/checks.index.tsx:519-700`). The only extra badge today is
  `Internal` (`:666-674`).
- Removing the samples means selecting eleven rows and using the bulk delete, whose dialog
  asks to type the count above 10 checks
  (`web/dash0/src/components/checks/delete-bulk.tsx:20`, `TYPED_CONFIRMATION_THRESHOLD`).
- After `2026-12-16-21` a sample that never worked is disabled with
  `sampleState: "unavailable"`. Without this spec it shows as a grey dot and a stale
  "Validating" badge, with no explanation and no way back but the generic enable toggle.
- The docs mention the samples in one table row (`web/docs/docs/configuration/index.md:344`).

## Why a spec

- Several screens (checks list, check page, dashboard, events), every locale, a destructive
  action, and a docs page: over the direct-fix size.
- Copy decisions: what a sample is called, and what "could not run here" says.

## Proposal

Read the design reference first (`web/dash0/src/routes/orgs/$org/design-reference.tsx`) and
reuse its primitives (`Badge`, `Alert`, `Button`, `AlertDialog`). If the "notice with two
actions" below has no entry there, add it in the same change.

### 1. Types and hooks (`web/dash0/src/api/hooks.ts`)

- `Check`: `sample?: boolean`, `sampleState?: "pending" | "ok" | "unavailable"`.
- `CheckStatsCounts`: `samples: number` (0 in `EMPTY_CHECK_STATS`).
- `useChecks` accepts the `sample` filter.
- A hook that keeps samples: the bulk `PATCH` with `changes: { sample: false }`, on the model
  of `useBulkUpdateChecks` (`hooks.ts:1364`). It invalidates the checks and stats queries.

### 2. Checks list

- **Badge.** A `Sample` badge (`variant="secondary"`, like `Internal`) on every row with
  `sample: true`. It must be visible at every width: the type column is hidden below `sm`
  (`checks.index.tsx:666`), so on a phone the badge sits on the line under the name. Tooltip:
  "Created at install so the dashboard is not empty. Edit it to make it yours, or remove it."
  Same badge in the split-view preview and in the by-host and grouped views (every place
  `CheckRow` or its siblings render a check).
- **Status of a paused sample.** For `sampleState: "unavailable"`, the status cell shows a
  neutral "Could not run here" badge (outline or secondary, never the red or amber tones)
  instead of the last status, and the `StatusDot` title says the same. Do it in one helper used
  by the list, the preview and the check page, not by patching `StatusBadge` for everyone:
  `StatusBadge` keeps taking a wire status.
- **Row menu** of a paused sample: "Try again" (enables the check, which the server turns back
  to `pending`) above the existing entries.
- **Notice.** Under the page header, next to `CheckRateLimitBanner` (`checks.index.tsx:2233`),
  when `stats.samples > 0`, an `Alert` (`data-testid="samples-notice"`):
  - text: "{{count}} of these checks are samples, created at install so the dashboard is not
    empty. They watch public sites (Google, GitHub, Cloudflare, solidping.io)."
  - when at least one sample is `unavailable`, a second sentence: "{{count}} could not run
    from this server and were paused, so no incident was opened."
  - a link "Show the samples" that sets the list to `?sample=true` (and "Show all checks"
    when the filter is on);
  - two buttons, shown only to a caller who may delete checks (same condition as the bulk
    delete entry): **Remove the samples** and **Keep them**.
- **Remove the samples.** Fetch the UIDs (`?sample=true`, the list is at most 15 long) and open
  `DeleteBulkDialog` with them. Add a prop that skips the typed confirmation for this caller:
  the dialog still shows the server's dry run (what will be deleted, what is skipped and why)
  and still needs a click on its destructive button. One button, one confirmation. After the
  delete, a toast names the count and the notice disappears. If the org has no other check,
  the dashboard falls back to its empty-state onboarding, which is the intended next step.
- **Keep them.** Calls the keep hook on every sample UID, toast "The samples are now regular
  checks", the badges and the notice disappear. No dialog: nothing is lost, and it can be
  undone by deleting the checks.
- A paused sample kept this way becomes an ordinary disabled check; say so in the toast when
  there is one ("{{count}} stay disabled").

### 3. Check page (`web/dash0/src/routes/orgs/$org/checks.$checkUid.index.tsx`)

- The `Sample` badge in the header, next to the type.
- An `Alert` above the header content, in the place of the demo note (`:536-543`), by state:
  - `pending` and the last result failed: "This sample has not succeeded from this server yet.
    If it still fails 10 minutes after its first failure it will be paused. A sample that
    never worked does not open an incident."
  - `unavailable`: title "Could not run here". Body: "This sample never succeeded from this
    server, so it was paused instead of opening an incident." Then "Last error:" and the last
    result's error text (`lastResult.output.error`, monospace, wrapped, not truncated), and for
    an `icmp` sample a link to the ICMP section of the docs
    (`https://docs.solidping.io/features/check-types#icmp`). Buttons: **Try again** and
    **Delete**.
  - `ok`: no alert. The badge is enough.
- Edit form (`checks.$checkUid.edit.tsx`): on a sample, one hint line under the title:
  "Changing the target makes this check yours: it stops being a sample."

### 4. Dashboard and events

- Dashboard (`web/dash0/src/components/dashboard/dashboard-page.tsx`): when
  `stats.samples > 0`, one compact line under the KPI tiles and above `AcquisitionPrompt`
  (`:561`): "{{count}} sample checks" with a link to the checks list filtered on the samples,
  and, when some are paused, "{{count}} could not run here" linking to the same list. No
  buttons here: the removal lives on the checks list. It must not push the status banner or
  the incident list down on a phone: one line, wrapping allowed.
- The getting-started checklist is not changed here. Spec `2026-12-16-23` (#1516) makes its
  first step count the user's own checks, using the `samples` stat.
- Events page (`web/dash0/src/components/dashboard/event-display.tsx`): an entry for
  `check.sample_unavailable` in both maps (emoji and icon, neutral tone, not the failure tone),
  label "Sample paused: could not run here", detail line with the error of the payload.

### 5. Copy and locales

- English strings in `web/dash0/src/locales/en/checks.json`, `dashboard.json` and
  `events.json`, with plural forms. Translate every string in every dash0 locale present when
  this is implemented (today `fr`, `de`, `es`, `zh`, `pt-BR`, `pt-PT`; a new locale merged in
  the meantime too). The parity and untranslated-value tests
  (`web/dash0/src/locales/*.test.ts`) must pass without adding to the allowlist, except for a
  word that is really identical.
- One word per concept in each language. "Sample" is already used for the create-check sample
  picker (`checks:loadSample`, "Load sample…"): use the same noun the locale already uses
  there. German: "Beispiel" and "Konnte hier nicht ausgeführt werden"; do not reuse "Ausfall"
  (outage) anywhere in these strings.
- No red, no "down", no "failed" in the wording of a paused sample: it is not an outage.

### 6. Docs

- New page `web/docs/docs/features/sample-checks.md`: what a fresh install seeds and which
  hosts it contacts, the `Sample` label, what happens to a sample that never succeeded (10
  minutes, paused, no incident, the error is kept), "try again", "remove the samples" and
  "keep them", and `SP_SAMPLE_CHECKS=false`. State the version that introduces it with the
  `Since vX.Y` line the docs use, with the number of the release that ships it: read it from
  the open release PR, never guess one.
- Link it from the `SP_SAMPLE_CHECKS` row (`configuration/index.md:344`) and from the first
  steps of `web/docs/docs/features/dashboard.md`.
- A screenshot of the checks list with the notice and one paused sample, compressed under the
  docs limit (`make lint-docs-media`).
- French docs: follow `web/docs/i18n/README.md` for the new page (translate it or let the
  manifest mark it as pending, whatever that workflow asks for a new page).

## Tests

- Unit (vitest), next to the components:
  - the status helper: `unavailable` renders "Could not run here" whatever the wire status,
    other states render the normal badge;
  - the notice: hidden at `samples: 0`, counts pluralized, second sentence only with a paused
    sample, buttons hidden for a viewer;
  - `DeleteBulkDialog` with the new prop asks for no typed count at 11 checks, and still does
    without it (positive control).
- Playwright, new `web/dash0/e2e/sample-checks.spec.ts`, against the side-car server of
  `wiki/testing/local-e2e.md`, seeding through `POST /api/v1/test/checks/samples`:
  - three samples (`ok`, `pending`, `unavailable` with an error text) and one ordinary check:
    the three carry the badge, the ordinary one does not; the paused one reads "Could not run
    here" in the list and shows the error text on its page;
  - "Try again" on the paused sample: it is enabled and reads `pending` through the API;
  - "Remove the samples": the dialog lists three checks and asks for no typed count; after
    confirming, the three are gone and the ordinary check is still there (the positive control
    of the removal), the notice is gone;
  - "Keep them" (fresh seed): no badge left, the notice is gone, the checks still exist;
  - the same list at a phone viewport: badge and "Could not run here" visible, the notice
    buttons reachable without horizontal scroll.
- The existing check list, bulk delete and dashboard specs still pass (test-mode seeds carry no
  marker, so they see no badge and no notice).

## Acceptance Criteria

- [ ] Every sample row carries a `Sample` badge at every viewport width, in every view of the
      checks list and on the check page.
- [ ] A paused sample reads "Could not run here" in neutral tones, and its page shows the last
      error with "Try again" and "Delete".
- [ ] The checks list shows the notice while the org has samples; "Remove the samples" deletes
      exactly the samples after one confirmation, "Keep them" turns them into regular checks.
- [ ] The dashboard shows one line about the samples, with no button, below the KPI tiles.
- [ ] The events page renders `check.sample_unavailable` with its own label.
- [ ] Every new string exists in every dash0 locale; locale tests pass.
- [ ] `features/sample-checks.md` exists, is linked from the configuration page, and names the
      release that introduced the behaviour.
- [ ] The PR carries screenshots, desktop and phone: first dashboard with a paused sample,
      checks list with the notice, the page of a paused sample, the removal dialog.
- [ ] `make lint` passes, the new and the touched Playwright specs pass.

## Open questions

1. **Where does "Remove the samples" live?** Recommended: on the checks list only, with a
   one-line pointer on the dashboard. Trade-off: one more click from the first screen; in
   exchange the first screen keeps its room for what is broken, and a destructive button is
   not the first thing a new user sees.
2. **Skip the typed count when removing samples?** Recommended: yes. The samples are ours,
   recreating one takes two clicks in the sample picker, and the dialog still lists what goes.
3. **Should "Keep them" exist?** Recommended: yes. Without it the label and the notice stay
   forever on an install whose owner likes the samples; with it the answer is recorded for the
   whole org in one click.
4. **Wording of the paused state.** Recommended: "Could not run here". The alternative,
   "Unavailable", reads as a statement about the target, which is exactly the false alarm the
   issue is about.

## Resolved open questions

1. "Remove the samples" lives on the checks list only, with a one-line pointer on the dashboard. (autopilot: recommended answer)
2. Skip the typed count when removing samples; the dialog still lists what goes. (autopilot: recommended answer)
3. Provide "Keep them", recorded for the whole org in one click. (autopilot: recommended answer)
4. Word the paused state "Could not run here". (autopilot: recommended answer)

## Closing the issue

This is the last of the three `pr: sample-checks` specs for #1513. The implementing PR body
**must** carry one `Closes #1513` line so the squash-merge closes it. When the specs are
archived to `specs/done/`, verify the issue is closed and, if the merge did not close it, close
it by hand:

    gh issue close 1513 --comment "Implemented by <PR or commit>; specs: <archived spec paths>"
