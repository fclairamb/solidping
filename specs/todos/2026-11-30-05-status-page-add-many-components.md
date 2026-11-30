---
model: sonnet
effort: medium
---

# The status page editor adds checks one at a time: one picker round-trip per check

GitHub Issue: https://github.com/fclairamb/solidping-business/issues/130

## Source

A user who had just created a status page then added every check of their organization to it, one at a time: open the "Select a check..." combobox, pick one check, click "Add Component", and repeat. That took about 17 round-trips (3 clicks each, about 80 s), then two "Remove" clicks to undo mistakes. A rage click was also recorded on the status page edit form the same night. The reporter expects a multi-select that skips checks already on the page, shortcuts to add all checks or a check group, and, optionally, an offer to start a new status page from all the checks of the organization.

The report is right about the single select. One correction: a check group can already be added as **one** component (the "group" tab of the same dialog). What is missing is adding several checks, or every check, in one action.

## Problem

- `web/dash0/src/routes/orgs/$org/status-pages.$statusPageUid.index.tsx:646` (`AddResourceDialog`) keeps a single `selectedUid`. Its "check" tab renders `ResourceTargetPicker` (`:428-512`), which uses the single-select `CheckPicker` (`:486`). `handleSubmit` (`:682`) sends one `useCreateResource` mutation and closes the dialog, so every check costs open, pick, and "Add Component" (`resource-add-submit`, `:764`).
- The backend only creates one resource per call: `POST /api/v1/orgs/:org/status-pages/:statusPageUid/sections/:sectionUid/resources` (`server/internal/app/server.go:2181`, `handlers/statuspages/service.go:2205`). A check already in the section trips the `(section_uid, check_uid)` unique index, so the service checks for it first (`service.go:~2247`).
- The building block for a multi-select already exists: `web/dash0/src/components/shared/check-multi-picker.tsx` (`CheckMultiPicker`, `kind: "checks" | "groups"`, already used by the maintenance-window and SLO report forms). It does not take an exclusion list today, while the dialog already computes `existingCheckUids`.
- The dialog is hidden for demo sessions (`:703`), because `POST .../resources` is outside the demo write allowlist. Any new endpoint must stay outside that allowlist too.

## Why a spec

- Possibly a new API endpoint (a bulk create) with an OpenAPI change, depending on the answer to the first open question.
- Product and UX decisions the reporter did not settle (the shortcuts, the behaviour on creation).
- The frontend change alone (multi-select with exclusions, "Add all", partial-failure handling, i18n, e2e test) is over the size of a direct fix.

## Proposal

1. **Multi-select in the "check" tab.** Replace `CheckPicker` with `CheckMultiPicker` (`kind="checks"`) in `ResourceTargetPicker`, and add an `excludeUids` prop to `CheckMultiPicker` (hide or disable the checks already in the section). The dialog state becomes `selectedUids: string[]`. The submit button reads "Add N components" and adds them all, in the order picked. The "group" tab stays single-select: one group is one component.
2. **"Add all checks" shortcut** in the dialog's check tab (`data-testid="resource-add-all-checks"`). It selects every check of the org that is not already in the section. The user reviews the selection, then submits.
3. **Creation.** See open question 1. With the recommended answer, a new endpoint `POST .../sections/:sectionUid/resources/bulk` takes `{"checkUids": [...]}`. In one transaction it inserts the missing ones at the end of the section, in the given order, skips the ones already present (reported in the response as `skipped`), rejects unknown or other-org checks with the existing validation error, and caps the list size (for example 200). It is not added to the demo allowlist. Update the OpenAPI spec and the generated client, and invalidate the section's resources query once.
4. **Toasts.** "N components added" (plus "M already on the page" when some were skipped). On an error, nothing is added (transactional) and the existing error toast is shown.
5. **i18n** for every new string, in every locale of `web/dash0/src/locales/*/statusPages.json`.
6. **Tests.**
   - Go: the bulk endpoint inserts in order, skips existing checks, rejects a check of another org, enforces the cap, and is refused for a demo session.
   - Vitest: `CheckMultiPicker` honours `excludeUids`.
   - Playwright: create a status page and a section, add 3 checks in one dialog submit, check that 3 rows exist. Then "Add all checks" adds only the remaining checks. Use the `acme` fixtures.
7. **Docs:** a line on multi-select and "Add all" in the status page docs under `web/docs/docs/`, if a page describes the editor.

## Open questions

1. **One bulk endpoint, or N calls to the existing one?** *Recommended: a bulk endpoint.* It is atomic (no half-added selection), it is one request and one cache invalidation, and it allows a server-side cap. The trade-off is a new endpoint and an OpenAPI change. N sequential calls from the client need no backend change, but they can partially fail and they make the order depend on the client.
2. **Offer "start from all checks" when a status page is created with no component?** *Recommended: not in this spec.* The "Add all checks" shortcut already covers it in two clicks. A prompt on creation adds another decision (which section, the order) for little gain. File it later if it is still asked for.
3. **"Add a check group" as one component per check of the group?** *Recommended: no.* The model already supports a group as a single component, which follows later changes to the group's membership. Expanding it would freeze the membership at the time it was added.

## Resolved open questions

1. Add a bulk endpoint that creates all the selected components in one transaction, skips checks already on the page, and caps the batch size server-side. (autopilot: recommended answer)
2. Do not offer "start from all checks" on status page creation in this spec; the "Add all checks" shortcut covers it. (autopilot: recommended answer)
3. Keep adding a check group as a single group component; do not expand it into one component per check. (autopilot: recommended answer)

## Closing the issue

This spec closes fclairamb/solidping-business#130. The implementing PR body **must** carry the line `Closes fclairamb/solidping-business#130` so the squash-merge closes it. When the spec is archived to `specs/done/`, check that the issue is closed. If the merge did not close it, close it by hand:

    gh issue close 130 --repo fclairamb/solidping-business --comment "Implemented by <PR or commit>; spec: <archived spec path>"
