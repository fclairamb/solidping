---
model: fable
effort: high
pr: own
automerge: false
---

# Discovery keeps promoted checks in step with their source, and shows the ones gone from it

GitHub Issue: https://github.com/fclairamb/solidping/issues/1588

Depends on `specs/todos/2026-12-19-02-check-listings-as-worker-tasks.md` (spec A), merged first.

## Source

Florent (#1588, design review of 2026-12-17 to 2026-12-19). Second of three specs for the issue. Spec A makes a check list what its target holds and stores the suggestions. This one covers what the issue calls reconciliation: a thing renamed at the source updates its check, a thing removed flags it "gone from source".

## Problem

After spec A, a promoted check is a copy taken at promotion time:

- A container renamed at the source keeps its row (the finding has the same key), and the row gets the new name and config, but the promoted check still carries the old ones and starts failing.
- Spec A sets `gone_at` on the row of a promoted check whose thing was missed `discovery.goneAfter` times in a row. Nothing shows it: the check API does not expose it and the checks list cannot filter on it.
- Nothing says which fields discovery may write on a check a person may also edit. Overwriting a hand edit every 15 minutes is not acceptable, and neither is never updating.

What spec A already stores, and this spec reads:

- `discovered_checks.applied`: the owned values promotion put on the check, `{"name": ..., "config": {...}}`.
- `SuggestedCheck.Owned`: the fields discovery may update for that suggestion.
- `discovered_checks.reconcile_error`, unused until now.

## Why a spec

- Discovery writes to checks that people own. The rule for who wins has to be exact and tested per case.
- It touches check versions, config-as-code, and the check API.

## Decisions

Decided by Florent:

| # | Decision |
|---|---|
| D4 | The number of missed listings before a thing counts as gone is set per check, `discovery.goneAfter` (2026-12-19). Spec A implements the count. |

Assumed, from the recommendations of the review. Overrule them in the review of this spec, not during the implementation.

| # | Assumption |
|---|---|
| A4 | Gone means a flag. The check keeps running. Nothing is paused or deleted. |
| B1 | Discovery may update the name and the config fields the suggester names in `Owned`. Never the slug, the type, the period, the regions, the labels, or any other field. A slug is in URLs, badges and manifests. |
| B2 | A field a person changed is left alone for good. |
| B3 | A change made by discovery is a check version with the origin `system` and a reason that starts with `discovery:`. `check_versions.origin` has a closed check constraint (`026_v0_38_0`), and a new value would mean rebuilding `check_versions` on SQLite. A real `discovery` origin can ride the next migration that touches that constraint. |
| B4 | A check under config-as-code (label `solidping-managed`, `handlers/checks/apply.go`) is never updated: its manifest owns it, and the next apply would undo the change. |

## Proposal

### 1. The three-way rule

Run in the sink of spec A (`discovery.RecordFindings`), for each row of the page that has `promoted_to_check_uid`, after its upsert. For each field in `Owned`, with S the value the suggester gives now, A the value in `applied`, and C the value on the check:

| Case | Action |
|---|---|
| S = A | Nothing. |
| S ≠ A and C = A | Update the check to S, then set A = S. |
| C ≠ A | A person changed the field: leave it, and keep A. |

- Values are compared after the normalization the check service applies on save, so a formatting difference is not a change.
- A name overridden at promotion is a hand edit from the first day: C ≠ A.
- The cost when nothing changed is one comparison in memory per promoted row: no query, no write. Load the promoted checks of the page in one query, only when a row's suggestion differs from its `applied`.
- All the fields that change for one check go in one update, and so in one version.

### 2. The update

- Through `checks.Service.UpdateCheck` (`handlers/checks/service.go`), so validation and the reconciliation of `check_jobs` apply. The call is made with the system change source, and the version it records has the origin `system` and the reason `discovery: <source check name> changed <fields>` (B3). That version is the audit trail and the way back: restoring the previous version is a hand edit, so discovery then leaves the field alone (C ≠ A).
- Never for a check with the label `solidping-managed` (B4). The row keeps its old `applied`, and `reconcile_error` says `managed`.
- An update the validation refuses is kept on the row as `reconcile_error` (the validation message, 500 characters at most), with `applied` unchanged, so it is tried again when S changes. A success clears `reconcile_error`.
- A deleted or missing promoted check: spec A already turns the row into a dismissed one when the check is deleted. A row that still points to a missing check is skipped.
- The update never touches the dependency edges. Removing the edge to the source is a hand edit, and discovery never recreates it.
- A check that runs `through` its source has almost nothing to reconcile: the endpoint and the credentials live on the source. Only its name and the identifier of the thing are owned.

### 3. Gone from source, on the check

- `CheckResponse` (`handlers/checks/service.go`) gains, on the single-check route and on the list when asked with `with=discovery`:

  ```json
  "discovery": {
    "sourceCheckUid": "b81d2f47-...",
    "sourceRegion": "@home",
    "relation": "depends",
    "lastSeenAt": "2026-12-19T00:10:00Z",
    "missingSince": null,
    "goneAt": null,
    "reconcileError": null,
    "handEdited": ["name"]
  }
  ```

  It is absent for a check no live row points to. `handEdited` lists the owned fields where C ≠ A.
- The checks list accepts `goneFromSource=true`, which keeps the checks whose row has `gone_at`.
- The flag clears by itself when the thing is listed again: spec A resets `gone_at` on the upsert.
- A check gone from its source keeps running and keeps its incidents. It is the admin who pauses or deletes it.
- Declared in `server/internal/app/openapi/openapi.yaml` in the same PR. The SDK repositories regenerate from it.

### 4. Source check deleted or discovery turned off

Spec A defines both. This spec only adds: when discovery is turned off or the source deleted, `reconcile_error` is cleared with the gone flags, and the `discovery` object of the promoted checks disappears once their rows are soft-deleted.

### 5. Docs in the same PR

`web/docs/docs/features/discovery.md`, in the "From a check" section spec A adds: what discovery updates on a promoted check and what it never touches, the hand-edit rule, checks under config-as-code, "gone from source" and `goneAfter`, with `Since v<the version that ships it>`.

## Out of scope

- The dashboard (spec C): the "Found by" card, the banner, the filter in the checks list.
- Pausing or deleting a check gone from its source.
- A `discovery` origin for check versions (B3).
- Notifications.

## Tests

Table-driven, in `server/internal/discovery/` and `server/internal/handlers/checks/`, on SQLite, with the Postgres layer for the queries.

- **The three cases, per field.** A source change is applied (S ≠ A, C = A). A hand edit is kept (C ≠ A) while another owned field of the same check is still updated. Nothing changed writes nothing: no version, no `updated_at` on the check (positive control: a real change does write one).
- **A rename at the source.** Same row, same promoted check, new name and new `containerName`, in one version.
- **A name overridden at promotion** is never overwritten.
- **The version.** Origin `system`, reason starting with `discovery:`. Restoring the previous version keeps the restored value at the next listing.
- **A managed check** is untouched, and its row says `managed`.
- **A refused update** leaves the check as it was, records `reconcile_error`, and is retried only when the source value changes again. A later success clears the error.
- **Never touched.** Slug, type, period, regions, labels and dependency edges are the same before and after a reconciliation that changes every owned field.
- **Gone.** A promoted check whose thing reached `goneAfter` misses has `discovery.goneAt` and is returned by `goneFromSource=true`. One miss fewer: it has neither. Listed again: both clear. The check ran during the whole time.
- **The `discovery` object** is absent on a check that was not promoted from a finding, and on the list without `with=discovery`.
- **OpenAPI**: `TestOpenAPI_EveryAPIRouteIsDocumented` and the response schema of the check.

## Open questions

1. **Origin of the version.** Recommended: `system` with the `discovery:` reason (B3), no migration. Alternative: add `discovery` to the constraint now, which swaps a constraint on Postgres and rebuilds `check_versions`, the table that holds every version of every check, on SQLite.
2. **`handEdited` in the API.** Recommended: yes, it is what lets the dashboard say why a check was not updated. Alternative: leave it out and show only `reconcileError`.

## Resolved open questions

1. Origin of the version: `system` with the `discovery:` reason (B3), no migration. (autopilot: recommended answer)
2. Expose `handEdited` in the API, so the dashboard can say why a check was not updated. (autopilot: recommended answer)

## Closing the issue

This spec is part of #1588 and does not close it. The implementing PR body carries `Part of #1588`, never `Closes`. Spec C closes the issue.
