---
model: fable
effort: high
pr: own
automerge: false
---

# The guide's first step is one field: monitor something of your own

GitHub Issue: https://github.com/fclairamb/solidping/issues/1516 (part 3 of 3)

Depends on:

- `2026-12-16-10-setup-guide-progress-endpoint.md` and `2026-12-16-11-setup-guide-sidebar-entry.md`
  (the progress endpoint, and the sidebar entry that leads back to the guide after this step sends the
  user to their new check);
- `2026-12-16-21` of issue #1513, which marks seeded sample checks (`checks.sample_state`, `sample` in
  the check API, a `samples` count in the check stats). Do not start this spec before that marker is
  on `main`. It is numbered after it for that reason.

## Source

A German video tutorial of SolidPing (recorded on v0.43, read from auto-translated captions) closes
the getting-started card at once and discovers the product by hand. The issue's third idea: make the
first step a single action on the user's own target ("monitor my URL") instead of a list to read.

Done when someone who has just installed SolidPing and opens the dashboard sees, as the first line
of the guide, a field in which to type an address of theirs, and has their own check running one
click later.

## Problem

- A fresh self-hosted install seeds sample checks (11 today, `loadSampleChecks` in
  `server/internal/jobs/jobtypes/job_startup.go`). The guide's first step, "Create your first check",
  is done when the organization has at least one check, so it is ticked before the user did anything.
  The card opens on "1 of 5 done" and its next step is "Get alerted when something breaks".
- The one-field quick create exists (`EmptyStateOnboarding`,
  `web/dash0/src/components/dashboard/empty-state-onboarding.tsx`), but only on an organization with
  zero checks. With the samples it is never shown on a self-hosted install. So the people the samples
  are meant to help are the ones who never get asked "what do you want to monitor?".
- Every step of the card is a link to a list page ("View checks", "Set up alerting"). The first thing
  the guide offers is a page to read.
- The seeded administrator signs in as `admin@solidping.io`. Wherever the quick create is shown to
  them (today with `SP_SAMPLE_CHECKS=false`), `suggestQuickTarget` pre-fills `solidping.io`, which is
  not theirs.

## Proposal

### Server

1. In `server/internal/handlers/onboarding` (spec `-10`), the `check` step becomes: the organization
   has at least one check **of its own**, that is `total - samples >= 1`, with `total` and `samples`
   counted exactly as the check stats count them after spec `2026-12-16-21` (not deleted, not internal;
   a sample is a check whose `sample_state` is not NULL). Reuse that spec's counting code or query: do
   not write a second definition of "sample".
2. Consequences to keep, and to cover by tests:
   - a sample the user kept (`PATCH` with `sample: false`) or edited is a check of their own;
   - checks seeded in test and demo run modes are not marked, so they count as own checks, and the
     existing E2E suite and the demo keep their current first step;
   - samples seeded before spec `2026-12-16-21` are not marked either (no backfill), so an install
     that predates it keeps its current first step;
   - an organization created on the hosted service has no samples: nothing changes for it.
3. The response shape does not change. Update the description of the `check` step in
   `server/internal/app/openapi/openapi.yaml` and `wiki/api-specification/orgs.md`.

### dash0: the first row

4. While the `check` step is not done, its row in `OnboardingChecklistCard`
   (`web/dash0/src/components/dashboard/onboarding-checklist.tsx`) holds a form instead of a link:
   - title: "Monitor something of your own";
   - description, when the organization has samples: "The {{count}} checks on this page are samples.
     Type an address of yours and SolidPing starts checking it." (plural forms per locale); without
     samples: "Type an address and SolidPing starts checking it.";
   - one text field (`inputMode="url"`, no autocomplete, no spellcheck, placeholder
     `https://example.com`, `data-testid="onboarding-quick-input"`), with a visible or
     screen-reader label;
   - one submit button, "Start monitoring" (`data-testid="onboarding-quick-submit"`). It is the card's
     single filled button while this step is the next one;
   - under it, a quiet link, "Other check types", to `/orgs/$org/checks/new`.
5. The field creates an **HTTP** check, with the rules the hero's HTTP tab already has
   (`validateTarget("http", …)`, `normalizeTarget`: `acme.com` becomes `https://acme.com`; the name
   is `HTTP — acme.com`). No type chips in the row: one decision, not two. An empty or unusable value
   shows the hero's message for HTTP (`dashboard:welcome.validation.*.http`) in the row, announced
   (`role="alert"`), with focus back in the field. The button is never disabled except while the
   request runs.
6. After the check is created, go to its page (`/orgs/$org/checks/$checkUid`), as the hero does: the
   first result arriving is the moment that matters. The sidebar entry of spec `-11` then reads one
   more step done and leads back to the guide.
7. The row with a form is not one big link: drop the stretched `after:absolute after:inset-0` target
   for this row only (a form inside a link target is not operable). The other rows keep it.
8. No focus on mount: the card sits under the status tiles, and taking the focus there would scroll a
   dashboard the user came to read. When the guide is opened through the sidebar entry
   (`#getting-started`), focus goes to the card's title as spec `-11` says, not to the field.
9. Pre-fill as the hero does (`suggestQuickTarget(user.email)`, selected on first focus, never
   re-applied after the user edits), with one more exclusion in
   `web/dash0/src/lib/quick-target-suggestion.ts`: no suggestion for the seed address
   `admin@solidping.io` (the server's own definition is `isDefaultEmail`,
   `server/internal/handlers/auth/email_change.go`). This also fixes the hero.
10. Once the step is done, the row is what it is today: ticked, muted, with the "View checks" link.
    Its title stays the new one in both states.
11. Do not copy the hero's logic. Extract what both need (validation, normalization, naming, the
    create call, the `checks` invalidation, the analytics event, the navigation) into one hook, e.g.
    `useQuickCheckCreate(org, { surface })` next to `quick-check-target.ts`, and make
    `EmptyStateOnboarding` use it. The hero keeps its three chips, its MCP block and its behaviour: its
    Playwright spec must pass unchanged, apart from a new case for the seed address.
12. `captureEvent("quick_check_created", …)` gains `surface: "hero" | "checklist"`, next to
    `checkType` and `targetSource`. Still never the target itself.

### What a fresh install looks like after this

13. Dashboard with the sample checks, then the card: "0 of 5 done", first row highlighted with the
    field and "Start monitoring". Typing `acme.com` and pressing Enter creates `HTTP — acme.com` and
    opens its page. Back on the dashboard, or through the sidebar entry, the guide reads "1 of 5 done"
    and its next step is alerting.
14. This applies to installs created after spec `2026-12-16-21` ships. That spec does not backfill
    the marker: samples seeded before the upgrade keep `sample_state` NULL and count as the
    organization's own checks, so an existing install keeps its ticked first step and sees no change.
    If the backfill question of that spec (its open question 3) is answered the other way, an install
    whose card reads "1 of 5 done" only thanks to the samples goes back to "0 of 5" after the upgrade;
    nothing has to change here for either answer. An organization whose guide is complete or hidden
    is not touched.
15. With `SP_SAMPLE_CHECKS=false`, or once every check is deleted, the organization has zero checks
    and the empty-state hero is shown, as today.

### Texts, reference, docs

16. Strings in every locale of `web/dash0/src/locales/` (`dashboard:onboarding.steps.check.*`: title,
    the two descriptions, field label, placeholder, submit, pending label, "Other check types"). German
    uses the Sie-form. The old description ("Pick something to monitor — a URL, a host, a
    certificate.") goes away.
17. Design reference, section "Onboarding checklist": add the card in its "nothing done yet" state,
    with the form row.
18. Docs, `web/docs/docs/tour.mdx`, section "From `docker run` to the first result": the first screen
    is the samples plus a guide whose first line is a field for your own address. Replace or add the
    screenshot (compressed, `make lint-docs-media`), state the "Since" version of the release that
    ships it, and follow `web/docs/i18n/README.md` for the translated copies.

## Tests

- `server/internal/handlers/onboarding`: only samples (step not done); samples plus one created check
  (done); only samples, one of them kept with `sample: false` (done); only an internal check (not
  done); unmarked seeded checks as in test mode (done).
- Unit, `web/dash0/src/lib/quick-target-suggestion.test.ts`: `admin@solidping.io` gives no
  suggestion; `alice@acme.com` still gives `acme.com` (positive control).
- Unit, the extracted hook or its pure parts: an empty value, an unusable one, a bare hostname, a
  full URL, a pasted trailing slash.
- Locale parity and untranslated-value tests (`web/dash0/src/components/dashboard/
  onboarding-checklist.test.ts` and the locale tests) pass with the new keys, plural forms included.
- Playwright, `web/dash0/e2e/onboarding-checklist.spec.ts`, on an organization that holds only marked
  samples (seeded with `POST /api/v1/test/checks/samples`, the test-mode endpoint of spec
  `2026-12-16-21`):
  1. the card reads "0 of 5 done", the `check` row is the next one and holds the field; no other row
     has a filled button;
  2. submitting an empty field shows the message and keeps the focus in the field;
  3. typing `acme.com` and pressing Enter lands on the new check's page, whose target is
     `https://acme.com`;
  4. the sidebar entry reads "1/5"; clicking it shows the card with the `check` row ticked and
     alerting as the next step;
  5. at 390 px wide the field and the button fit on the row without horizontal scrolling and are
     easy to tap.
- The existing case "a fresh org's card: appears with the check step ticked…" keeps passing: its
  organization gets its check through the API, which is a check of its own.
- `web/dash0/e2e/empty-state-onboarding.spec.ts` passes unchanged, plus: a session signed in as the
  seed address gets an empty field.
- Screenshots for the PR, before and after, of a fresh normal-mode install's dashboard (desktop and
  phone): "1 of 5 done" with a ticked first step before, the field after.

## To verify

- The names from spec `2026-12-16-21` as merged (`checks.sample_state`, `sample` and `sampleState` in
  the check API, `samples` in the check stats, `PATCH` with `sample: false`,
  `POST /api/v1/test/checks/samples`): this spec was written against its draft (PR #1532).
- Whether the stats `samples` count reaches the card for free: the dashboard already loads the
  counters and passes `totalChecks` to `OnboardingChecklist`; pass `samples` the same way.
- That a demo session, which may only create a few checks of its own, still sees a sensible first
  row (demo seeds are unmarked, so the step should already be done there).

## Open questions

- After creating the check, stay on the dashboard with the row ticking itself, or open the check's
  page? Recommended: open the check's page, as the hero does, and rely on the sidebar entry to come back.
- One field for HTTP only, or the hero's three chips (HTTP, Ping, SSL) in the row? Recommended: one
  field. The row is one line of a list; the chips are one click away behind "Other check types".

## Resolved open questions

- After creating the check, open the check's page, as the hero does; the sidebar entry brings the user back. (autopilot: recommended answer)
- The row is one field, HTTP only; the other types stay behind "Other check types". (autopilot: recommended answer)

## Not in scope

- Removing, hiding or labelling the sample checks, and the incidents they open (issue #1513).
- The other four steps. In particular, the alerting step still links to the integrations page. On a
  self-hosted install without SMTP an email channel cannot send, and the tutorial never finished its
  notification setup; whether the guide should steer such an install to another channel is a
  separate question, not answered here.
