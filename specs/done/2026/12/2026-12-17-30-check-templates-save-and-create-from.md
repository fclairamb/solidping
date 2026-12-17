---
model: fable
effort: high
pr: check-templates
---

# Check templates: save a check as a template, create a check from a template

GitHub Issue: https://github.com/fclairamb/solidping/issues/1592

First of five specs for #1592, delivered in one PR (`pr: check-templates`). This one is the
base the three others build on: what a template is, how one is made from a check, and how a
check is created from one inside the same instance. `2026-12-17-31` updates the checks made from
a template, `2026-12-17-32` shares a template by link and imports one from a URL,
`2026-12-17-33` holds a JavaScript check to a list of hosts.

## Source

#1592 asked for an "Add to SolidPing" button that third-party sites would embed, with a
versioned template format carried in a URL. The maintainer's answer, in the issue's Discord
thread: nobody has a reason to embed that button today, but the idea behind it is right.
Checks should be reusable as **templates**, for two uses at once:

- inside an organization or an instance: write a check once, create many from it, and later
  update them together;
- between people: "just monitor it like this". His example is a Keycloak login check, 20 lines
  of JavaScript nobody writes unless they can copy them.

He prefers a template to be a check of an organization over a JSON file in a git repository:
"you create a check, test it works, turn it into a template".

Done when a member can turn a tested check into a template that never runs, and create a check
from a template of an organization they belong to, with the new check carrying where it came
from.

## Decisions already taken (not open)

1. A template **is a check row**, in a real organization. No template table, no template format
   of its own.
2. **No new column on `checks`.** A template is marked by a reserved label and `enabled = false`.
3. A template is addressed by **organization slug + check slug** (`acme/keycloak-login`), not
   only by uid.
4. A check created from a template keeps **the source template as a label value**.
5. One "create from template" path serves both uses. What differs is the label it writes:
   *linked* (kept in sync, spec `-31`) or *source* (a copy, never resynced).
6. A check created from a template also keeps a **hash** of the template it was copied from.

## What exists

- `POST /api/v1/orgs/:org/checks/:checkUid/clone` (`CloneCheck`,
  `server/internal/handlers/checks/service.go:5478`): a server-side copy inside one
  organization. Labels and connections are re-linked, runtime state is not copied.
- The config-as-code document (`exportCheckV2`, `server/internal/handlers/checks/export_v2.go:68`)
  and its `secrets: stripped` rule: declared secrets never appear in an export, and
  `validate_document.go` tolerates their absence for a stripped document.
- `checkversion.Snapshot` (`server/internal/checkversion/snapshot.go`): the canonical, secret-free
  definition of a check, with `Canonical()` and `Hash()`.
- One reserved label already: `solidping-managed` (`ManagedLabelKey`,
  `server/internal/handlers/checks/apply.go:36`). Nothing stops a user from writing it by hand
  today.
- Label keys match `^[a-z][a-z0-9-]{2,50}$`, values are 1 to 200 characters
  (`server/internal/db/models/label.go`).
- The checks list hides internal checks by default and has a `sample` filter
  (`ListChecksFilter`, `server/internal/db/models/check.go:934`).

## Proposal

### 1. Reserved labels

| Key | On | Value |
|---|---|---|
| `solidping-template` | the template | `private` (this spec), `link`, `listed` (spec `-32`) |
| `solidping-template-linked` | a check kept in sync with a template | `<org>/<slug>` |
| `solidping-template-source` | a copy of a template | `<org>/<slug>`, or what spec `-32` defines for other instances and URLs |
| `solidping-template-hash` | both kinds of created check | the template hash (below), 64 hex characters |

A created check carries `-linked` or `-source`, never both.

Add `models.IsReservedTemplateLabelKey(key)` (the four keys above) and enforce it in **every**
path that takes labels from a caller: create, `PATCH`, `PUT /:slug` upsert, bulk update, clone
request, `/checks/apply`, `/checks/import`, the manifest apply, the MCP tools, and the label
endpoints (rename, delete, merge). Rule:

- a caller-supplied label map that **adds, changes or removes** a reserved template label is
  refused with `400 VALIDATION_ERROR` naming the key. A map that repeats the stored value is
  accepted, so a `GET` then `PATCH` round trip of the whole check keeps working;
- `/checks/apply` and `/checks/import` do not fail a whole document for it: they keep the
  stored reserved labels of an existing check, drop reserved keys on a check they create, and
  say so in the plan. Model it on `IgnoreManagedLabel`
  (`server/internal/handlers/checks/diff.go:117`);
- only the endpoints of this spec and of `-31`, `-32` write these labels, through one internal
  helper.

Write the guard in one place, and test it per path with a table: the visibility of a template
(spec `-32`) rests on nobody else being able to write `solidping-template`.

`solidping-managed` stays as it is: this spec does not change its behaviour.

### 2. What a template is

A check with the label `solidping-template`. Rules, enforced server-side:

- `enabled` is false and cannot become true: `PATCH` with `enabled: true`, a bulk enable, an
  apply or import that would enable it, and "run now" answer `409 CONFLICT`, code
  `TEMPLATE_CANNOT_RUN`. No job is ever materialized for it.
- It holds **no secret**. Its declared secret fields are empty (same set as
  `checkversion.HiddenConfigKeys`), and a write that sets one is refused. For a JavaScript check
  the `secrets` map keeps its **keys with empty values**, so a reader knows which credentials
  the script expects. If the stored shape cannot hold an empty secret, keep the list of expected
  secret names in a non-secret config key the js config already accepts, and say which in the PR.
- Saving it validates the config with the tolerance `validate_document.go` already has for
  `secrets: stripped`: a missing declared secret is not an error on a template.
- It is left out of: the default checks list, the dashboard counters and `GET /checks/stats`,
  the `MaxChecks` quota (`quotaCountedRates`, `server/internal/entitlements/usage.go:308`), the
  check rate, status pages, dependencies, maintenance windows, the status badge endpoint,
  monitoring coverage and the uptime reports. It cannot be picked in any of those forms.
- `GET /checks?template=true` lists the templates only; without the parameter they are not
  returned (add `Template *bool` to `ListChecksFilter` on both engines, next to `Sample`).
  `GET /checks/:checkUid` returns a template like any check, with `"template": {"visibility":
  "private"}` in the payload. A check made from a template returns
  `"templateSource": {"kind": "linked" | "source", "ref": "acme/keycloak-login", "hash": "…"}`.
  Both are read-only projections of the labels.
- Deleting a template is allowed. Checks made from it keep their labels (spec `-31` shows them
  as orphans).

### 3. The template hash

One function in `checkversion`, used everywhere a hash of a template is needed:

```
TemplateHash(snapshot) = hex(sha256(canonical JSON of {type, config, period}))
```

with `config` already stripped of hidden keys, as in `Snapshot`. Name, slug, description,
labels, regions, group and `enabled` are **not** part of it: they belong to each check. `type`,
`config` and `period` are what a template owns. Parsed and canonical, never the bytes received:
the same template in JSON and in YAML, or reformatted, has the same hash.

### 4. Save a check as a template

`POST /api/v1/orgs/:org/checks/:checkUid/template`, body `{name?, slug?, description?}`, role:
the same as creating a check. It creates a **copy**; the source check is not touched and keeps
running.

- Built on `cloneBuildCheck`, then: secrets emptied (rule above), `enabled = false`, label
  `solidping-template: private`, the source check's own reserved template labels not copied,
  connections not copied, group kept.
- Default name `<name> (template)`, default slug `<slug>-template`, resolved through the same
  slug race handling as clone.
- Refused for: a template (`409`), an internal check, a passive check type whose config is
  server-minted (heartbeat token, inbound email address), a browser-sealed check (its config
  is bound to its secrets). Each with a `VALIDATION_ERROR` that says why.
- Returns the created template (`201`).

### 5. Create a check from a template

`POST /api/v1/orgs/:org/checks/from-template`, role: the same as creating a check. Body:

```json
{
  "template": "acme/keycloak-login",
  "linked": true,
  "name": "Keycloak login (prod)",
  "slug": "keycloak-login-prod",
  "config": { "env": { "BASE_URL": "https://sso.acme.com" }, "secrets": { "PASSWORD": "…" } },
  "regions": ["eu1"], "checkGroupUid": "…", "labels": { "env": "prod" }, "enabled": true
}
```

- `template` is `<org>/<slug>` on this instance. The caller must be a **member of the template's
  organization** (any role). Spec `-32` adds the templates readable without membership. Not
  found and not readable answer the same `404`.
- The new check takes `type`, `period` and `config` from the template. `config` in the body is
  merged over the template's config (deep merge on objects, replacement on scalars and arrays),
  so the caller only sends what differs: the target, the `env` values, the secrets.
- The other fields are the normal create fields. The check goes through the same validation,
  quota, period floor and demo rules as `CreateCheck`: reuse that path, do not write a second
  one.
- Labels written by the server: `solidping-template-linked` (when `linked` is true) or
  `solidping-template-source`, with `acme/keycloak-login`, and `solidping-template-hash` with
  `TemplateHash` of the template **as read in this request**.
- `linked: true` is only accepted for a template of this instance. It is the default when the
  template is in the caller's own organization, `false` otherwise.
- The check version recorded for the creation has reason `created from template
  acme/keycloak-login`.

A template renamed or moved (slug change, organization slug change) rewrites, in the same
transaction, the `-linked` and `-source` label values that point to it on this instance.

### 6. Dashboard

Read the design reference first (`/d/orgs/default/design-reference`), reuse its primitives.

- **Checks list row menu and check page menu**: "Save as template…" next to Clone
  (`web/dash0/src/routes/orgs/$org/checks.index.tsx:587`,
  `web/dash0/src/components/checks/detail/check-detail-header.tsx:209`). It navigates to a
  dedicated route (`/checks/$checkUid/save-as-template`, no modal: editing rule of `AGENTS.md`)
  with name, slug, description and the note "Secrets are not copied". Saving lands on the
  template's page.
- **Templates in the checks list**: a "Templates" link above the list opens
  `/checks?template=true`, in the manner of the samples notice. A template row has a
  **Template** badge at every width, no status dot, no uptime bar.
- **Template page**: the normal check page without results, incidents, badges and run-now.
  It shows the address `acme/keycloak-login` with a copy button, and a primary action
  "Create a check from this template".
- **Create from a template**: `/checks/new?template=acme/keycloak-login` opens the normal new
  check form prefilled from the template (`web/dash0/src/components/shared/check-form.tsx`).
  Type and period are prefilled; the type cannot be changed. The form marks what the reader
  has to fill:
  - every declared secret the template expects, empty and required;
  - the target field of the type (the one `checkerdef.ExtractTargetHost` reads);
  - for a JavaScript check, every `env` entry (the script's parameters).
  A "Keep in sync with the template" switch maps to `linked`, shown only when it is allowed.
  The new-check page also gets a "From a template" entry listing the templates of the
  organizations the user belongs to.
- **A check made from a template** shows "From template acme/keycloak-login" on its page, as a
  link when the reader can open the template.
- Every string through i18n, every page usable on a phone.

### 7. API contract, docs

- Declare the two new routes, the `template` filter, the two payload fields and the
  `TEMPLATE_CANNOT_RUN` code in `server/internal/app/openapi/openapi.yaml`
  (`TestOpenAPI_EveryAPIRouteIsDocumented`).
- New docs page `web/docs/docs/features/check-templates.md`: what a template is, how to make
  one, how to create a check from one, what is and is not copied. It states the version that
  introduces it. Link it from `guides/prefill-check-links.md` and from `config-as-code.md`
  (what apply and import do with the reserved labels).
- Screenshots in the PR: the row menu, the save-as-template page, the template page, the
  prefilled form, on desktop and on a phone.

## Mockups

Drawings of the screens this spec describes. They illustrate the proposal: layout, wording and sample
data are not binding, and the text of the spec wins where they differ.

The checks list, with "Save as template…" in the row menu:

![The checks list, with Save as template… in the row menu](/specs/assets/2026-12-17-check-templates/01-checks-list-save-as-template.png)

The "Save as template" form:

![The Save as template form](/specs/assets/2026-12-17-check-templates/02-save-as-template.png)

The template page: address, definition, linked checks:

![The template page: address, definition, linked checks](/specs/assets/2026-12-17-check-templates/03-template-page.png)

A new check from a template, with its inputs to fill in:

![A new check from a template, with its inputs to fill in](/specs/assets/2026-12-17-check-templates/04-new-check-from-template.png)

## Tests

- Go, both engines: the reserved-label guard, one row per write path (must fail before the
  guard exists, including for `solidping-template` written through bulk update and import).
- Go: a template cannot be enabled, run, put on a status page or counted in stats and quota;
  `?template=true` lists it and the default list does not.
- Go: save as template copies no secret (assert on the stored row, for a type with a password
  field and for a js check with a `secrets` map), leaves the source untouched.
- Go: from-template merges `config`, writes the three labels, refuses a template of an
  organization the caller is not in with `404`, refuses `linked` when not allowed, applies the
  quota.
- Go: `TemplateHash` is stable across key order and ignores name, labels and regions.
- Go: renaming a template rewrites the label values of its checks.
- Playwright: save a check as a template, create a check from it, see the source on the new
  check; the template is absent from the default list and present under Templates. A positive
  control for each absence.

## Open questions

1. **Reserved label or the `internal` flag to hide templates?** Recommended: the label, with a
   `template` list filter. `internal` already hides a check from the list and from the quota,
   but it means "created by the system" and exempts a check from the period floor; reusing it
   would make templates inherit rules written for something else.
2. **The hash as a label makes one label value per template version**, which shows up in the
   label suggestions. Recommended: leave the reserved template keys out of the label
   suggestions and of the label facets, and show them on the check page as read-only.
3. **Explicit inputs.** This spec treats declared secrets, the target field and the js `env`
   map as the inputs of a template. A template cannot say "this other field must be changed"
   or attach a help text to one. Recommended: ship without, and add a placeholder syntax only
   when a real template needs it; the description field carries the instructions meanwhile.

## Resolved open questions

1. Hide templates with the reserved label, plus a `template` list filter; do not reuse the `internal` flag. (autopilot: recommended answer)
2. Leave the reserved template label keys out of the label suggestions and the label facets; show them read-only on the check page. (autopilot: recommended answer)
3. Ship without explicit inputs or a placeholder syntax; the description field carries the instructions. (autopilot: recommended answer)
