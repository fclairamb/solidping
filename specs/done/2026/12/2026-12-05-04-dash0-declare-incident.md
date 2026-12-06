---
model: sonnet
effort: medium
pr: batch
automerge: false
---

# The dashboard cannot declare an incident from the incidents page

## Problem

Issue #1263 (point 1) asks for a button to create an incident by hand.

The backend has it since v0.60.0 (spec 2026-11-29-04): `POST /api/v1/orgs/{org}/incidents` (`declareIncident`, route at `server/internal/app/server.go:1646`, body `DeclareIncidentBody` at `server/internal/handlers/incidents/handler.go:485-493`: `title`, `severity`, `description`, `check`, `checkGroup`). Slack has a modal for it. dash0 never calls the endpoint: the incidents page (`web/dash0/src/routes/orgs/$org/incidents.index.tsx`) only lists, and `web/dash0/src/api/hooks.ts` has no declare hook (ack, snooze and resolve are at `hooks.ts:3044-3072`).

The only "Declare incident" button in dash0 is on a status page (`status-pages.$statusPageUid.index.tsx:1615`), and it creates a status page publication, not an internal incident.

## Proposal

Frontend only. No API change.

1. `web/dash0/src/api/hooks.ts`: add `useDeclareIncident(org)` next to `useResolveIncident` (`hooks.ts:3072`). It posts to `/api/v1/orgs/{org}/incidents` and invalidates the incidents queries.
2. `web/dash0/src/routes/orgs/$org/incidents.index.tsx:319-330`: add a "Declare incident" button in the `PageHeader` actions, next to the insights button. `data-testid="incidents-declare-button"`. It links to the new route. Hide it for roles that cannot write (same rule as the other write actions of the page).
3. New route `web/dash0/src/routes/orgs/$org/incidents.new.tsx` (a page, not a modal, per `web/dash0/AGENTS.md`). Fields:
   - title (required, 150 characters max, `MaxDeclaredTitleLength` in `server/internal/handlers/incidents/declare.go:34`)
   - severity: critical, major (default), minor
   - description (optional, 3000 characters max)
   - target (optional): nothing, one check, or one check group. Never both.
   On success, navigate to the new incident's page (`/orgs/$org/incidents/$incidentUid`). Show the API errors inline: validation, check or group not found, `this check group already has an open incident` (409).
4. Reuse the primitives of the design reference (`design-reference.tsx`) and the check and group pickers that already exist. Every input carries a `data-testid`.
5. Translations in the five locales (`web/dash0/src/locales/<lang>/incidents.json`). Reuse the wording of `incidents:publications.declareIncident` ("Declare incident") for the button.
6. Docs: `web/docs/docs/features/incidents.md`, a short section on declaring an incident from the dashboard. `CHANGELOG.md` per `wiki/conventions/changelog.md`.

## Tests

- `web/dash0/e2e/incident-declare.spec.ts` (side-car server, `wiki/testing/local-e2e.md`):
  - declare with a title only: lands on the incident page, the incident shows "Declared by a person" and appears in the list.
  - declare on a check: the incident names that check.
  - empty title: the form refuses to submit and shows the error, no incident is created (assert the list count is unchanged, with the title-only case as the positive control).
  - a viewer role does not see the button.
- Unit test of the form if it holds logic (target is check or group, never both).
- `bun run lint`, `bun run test:unit` (locale parity), `bun run lint:e2e`, `bun run typecheck:e2e`.

## To verify

- Which check and check-group pickers exist in dash0 and can be reused.
- How the incidents page decides the role can write (the button must follow it).
- The exact shape of the declare response (the incident UID to navigate to).
