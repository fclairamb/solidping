---
model: fable
effort: high
pr: check-templates
---

# Check templates: update the checks linked to a template, all at once

GitHub Issue: https://github.com/fclairamb/solidping/issues/1592

Second of five specs for #1592 (`pr: check-templates`), after `2026-12-17-30` (what a template
is, `from-template`, the reserved labels, `TemplateHash`). Internal use only: the checks that
carry `solidping-template-linked`. A copy (`solidping-template-source`) is never updated by
anything in this spec.

## Source

The maintainer's first use for templates is internal: create several checks from one template,
then change the template and update them together. An agency keeping one "templates"
organization and one organization per customer is the typical case.

Done when someone who edited a template can see which linked checks are behind it, review what
would change, and bring them up to date in one action, without losing what each check set for
itself.

## What exists

- A linked check carries `solidping-template-linked: <org>/<slug>` and
  `solidping-template-hash` (spec `-30`). The hash is `TemplateHash` of the template when the
  check was created or last updated from it.
- Every edit of a check, a template included, records a row in `check_versions` with its
  secret-free `Snapshot` (`server/internal/db/models/check_version.go`), 100 applied versions
  kept per check (`CheckVersionRetention`).
- `/checks/apply` already has the "plan, then apply" shape, with a dry run
  (`server/internal/handlers/checks/plan.go`, `apply.go`).
- Version origins are constrained in SQL to
  `user, api, apply, mcp, system, ai_generate, ai_repair`
  (`server/internal/db/postgres/migrations/026_v0_38_0.up.sql:69`).

## Proposal

### 1. What a template owns

`type`, `config` and `period`: the fields `TemplateHash` covers. Everything else belongs to
each check and is never touched by an update: name, slug, description, labels, group, regions
and placement, `enabled`, thresholds, channels, dependencies, and every secret value.

### 2. Is a linked check up to date

A linked check is **up to date** when its `solidping-template-hash` equals `TemplateHash` of
the template now, **behind** otherwise, and **orphan** when the template no longer exists or
is no longer a template.

`GET /api/v1/orgs/:org/checks/:checkUid/template/linked` (on the template) returns the linked
checks the caller can see, each with `{uid, slug, name, organization, state}`, plus
`hiddenCount`: how many linked checks sit in organizations the caller is not a member of. No
name, slug or organization of those is returned.

### 3. The merge

Updating one linked check is a three-way merge on `config`, per path:

- **base**: the template as it was when the check was last updated from it. Find it among the
  template's `check_versions`: the newest applied version whose `TemplateHash` equals the
  check's `solidping-template-hash`.
- **theirs**: the template now.
- **ours**: the linked check now.

For each leaf path of `config` (objects are walked, arrays and scalars are leaves):

| base → theirs | base → ours | Result |
|---|---|---|
| unchanged | any | keep ours |
| changed | unchanged | take theirs |
| changed | changed, to the same value | keep it |
| changed | changed, to another value | keep ours, report a **conflict** on that path |

A path removed by the template is removed from the check unless the check changed it. A path
added by the template is added. Declared secret paths are never part of the merge: the check's
secrets stay. `type` never changes (a template's type cannot be edited, see below). `period`
follows the same rule as one path.

This is what keeps each check's own target and `env` values: the creator changed them from the
template's example values, so they differ from the base and are kept.

When the base cannot be found (pruned past 100 versions, or the hash matches no version), the
check is reported as **needs review**: the plan shows the plain diff between the check and the
template, and that check is only updated when the caller selects it explicitly, taking the
template's value on every path except the declared secrets, the type's target field and, for a
JavaScript check, the `env` entries whose key the check already has.

A template's `type` cannot be changed once it has linked checks (`409 CONFLICT`,
`TEMPLATE_HAS_LINKED_CHECKS`).

### 4. Plan, then apply

`POST /api/v1/orgs/:org/checks/:checkUid/template/propagate` on the template. Role: check edit
rights on the template.

- `?dryRun=true` returns the plan and writes nothing: per linked check, `state` before, the
  list of `{path, from, to}` changes with secret-bearing values masked the way a config-as-code
  plan masks them, the conflicts, and `action`: `update`, `none` (already up to date),
  `needsReview`, `skipped` with a reason.
- Without `dryRun`, body `{checkUids?: [...]}`: the checks to update, default every check whose
  action is `update`. A `needsReview` check is only updated when listed.
- **Whose checks.** A linked check is updated only when the caller has check edit rights in
  **that check's organization** (and on that check, where teams restrict it). The others come
  back as `skipped` with reason `noAccess`, counted but not named when the caller cannot see
  them.
- Each updated check goes through the normal update path: validation, period floor, version
  recording, job reconcile, audit. Its `solidping-template-hash` is set to the template's
  current hash in the same write. A check whose merged config fails validation is not written
  and comes back as `failed` with the validation message; the others still apply.
- The recorded check version has origin `apply` and reason
  `updated from template <org>/<slug>`. No new origin value, so no constraint migration.
- The response lists what was done per check. The operation is safe to repeat: an up to date
  check is `none`.

Nothing is propagated automatically when a template is saved.

### 5. Detach, relink

- `DELETE /api/v1/orgs/:org/checks/:checkUid/template-link` on a linked check turns
  `solidping-template-linked` into `solidping-template-source` with the same value. The hash
  label stays. The check is a copy from then on.
- No relink endpoint in this spec: a detached check is linked again by creating a new one.

### 6. Dashboard

- **Template page**: a "Linked checks" section with the count per state ("12 linked, 3
  behind"), the list (name, organization when it is not the current one, state), and
  "Update linked checks". The hidden count reads "and 4 in organizations you cannot see".
- **Update flow** on a dedicated route (`/checks/$checkUid/update-linked`): the plan as a list
  of checks, each expandable to its changes and conflicts, a checkbox per check, the
  `needsReview` ones unchecked by default with the reason. "Update 9 checks" applies and shows
  the result per check on the same page.
- **Linked check page**: "Linked to template acme/keycloak-login", its state (up to date,
  behind, template deleted), "Detach" with a confirmation that says the check stops following
  the template.
- **Editing a linked check** stays allowed. The form says, under the fields a template owns,
  that a change there is kept on the next update only where the template did not change the
  same field.

### 7. API contract, docs

- OpenAPI for the three routes and the `TEMPLATE_HAS_LINKED_CHECKS` code.
- Docs: a "Keep checks in sync" section in `features/check-templates.md`, with the merge table
  in plain words and the agency example (`acme` as the agency, `acmetech` as a customer).
- Screenshots in the PR: the linked checks section, the plan with a conflict, the result.

## Mockups

Drawings of the screens this spec describes. They illustrate the proposal: layout, wording and sample
data are not binding, and the text of the spec wins where they differ.

The template page: address, definition, linked checks:

![The template page: address, definition, linked checks](/specs/assets/2026-12-17-check-templates/03-template-page.png)

Update linked checks: the plan, before anything is applied:

![Update linked checks: the plan, before anything is applied](/specs/assets/2026-12-17-check-templates/05-update-linked-checks.png)

## Tests

- Go, table-driven, on the merge function alone: each row of the table above, a removed path,
  an added path, nested objects, arrays as leaves, secrets never touched, `period`.
- Go: base found by hash among versions; base missing gives `needsReview`.
- Go: propagate dry run writes nothing; apply updates the hash label, records an `apply`
  version with the reason, skips a check in an organization where the caller is only a viewer,
  and never returns the name of a check in an organization the caller is not in.
- Go: a check whose merged config is invalid is reported `failed` and the rest apply.
- Go: detach swaps the label and the check is then absent from `…/template/linked`.
- Playwright: edit a template, see "1 behind", run the update, see "up to date"; a check that
  changed its own URL keeps it.

## Open questions

1. **Reuse the `apply` origin, or add `template`?** Recommended: reuse `apply` with the reason
   text. A dedicated origin reads better in the history page but needs a migration that
   rewrites the `check_versions` origin constraint on both engines, for a label.
2. **Should an update wait for approval on each check** (a proposed version, as AI repair
   does)? Recommended: no. The person propagating reviewed the plan, and has edit rights on
   each check updated. A per-check approval would turn one action into as many as there are
   checks.
3. **Thresholds** (confirmation and recovery periods, degraded detection) are not owned by the
   template, because `Snapshot` does not carry them and they are often tuned per check.
   Recommended: keep them per check; a check created from a template sets them like any
   new check.

## Resolved open questions

1. Reuse the `apply` origin with the reason text; no new `template` origin. (autopilot: recommended answer)
2. No per-check approval: an update applies directly once the plan is reviewed. (autopilot: recommended answer)
3. Thresholds (confirmation/recovery periods, degraded detection) stay per check, not owned by the template. (autopilot: recommended answer)
