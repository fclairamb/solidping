---
model: sonnet
effort: high
pr: vendor-status-uptime-com
automerge: false
---

# vendor-status cannot read status pages hosted by Uptime.com

Source: discussion #953.

## Problem

The `vendor-status` check only reads the Atlassian Statuspage v2 summary
(`server/internal/checkers/checkvendorstatus/summary.go:16`, `/api/v2/summary.json`).
A vendor whose status page is hosted by Uptime.com answers 404 there, so the check
ends in error on every run ("not a Statuspage v2 summary", `summary.go:110`).

Uptime.com pages expose their state as JSON at `{root}/statuspage/<slug>/ajax`,
on the vendor's custom domain and on `https://uptime.com`. It is the endpoint the
page's own front-end polls (not a documented API). Observed on 2026-11-28:

```json
{ "error": null, "fields": {}, "data": {
    "name": "Acme Status", "slug": "acme", "public_url": "/statuspage/acme",
    "global_is_operational": true,
    "components": [
      { "id": 337693, "is_group": false, "name": "Acme Website", "group": null,
        "status": "operational", "subcomponents": [] },
      { "id": 337694, "is_group": true, "name": "Europe", "status": "operational",
        "subcomponents": [
          { "id": 337727, "is_group": false, "name": "Acme API [EU]", "group": 337694,
            "status": "operational" } ] } ],
    "active_incidents": [], "upcoming_maintenance": [] } }
```

Component `status` values: `operational`, `under-maintenance`, `degraded-performance`,
`partial-outage`, `major-outage`, plus `notification` (present in the page's
`componentStatusRank` map only). `global_is_operational` is false during maintenance
too, so it is not an outage signal.

The root HTML page (`{root}/`) contains the slug as `"public_url": "/statuspage/<slug>"`.

## Proposal

Same check type, second page format. No new check type (the advertised type count
does not move).

1. **Config** (`checkvendorstatus/config/config.go:22`): add `Format string
   json:"format,omitempty"`, values `statuspage` and `uptime-com`, empty meaning
   "not detected yet". `Validate()` rejects any other value. Read and write it in
   `FromMap` / `GetConfig`. Add a `SchemaNotes` line and regenerate the schema
   (`go generate ./internal/checkers/schemas/...`).
2. **URL** (`config/validate.go:12`, `NormalizeURL`): also strip a
   `/statuspage/<slug>` suffix (with or without `/ajax`) so the stored `url` is the
   page root. Keep the slug: add `Slug string json:"pageSlug,omitempty"` to the
   config, filled from the suffix when the user pasted it, otherwise by detection.
3. **Reader** (new `checkvendorstatus/uptimecom.go`): fetch
   `{root}/statuspage/<slug>/ajax` through the same `checkhttp.HTTPChecker` as
   `fetch` (`summary.go:94`), decode `data`, and convert it into the existing
   `summary` struct (`summary.go:25`) so `judge` (`checker.go:91`), the output and
   the incident message are reused unchanged:
   - `Page.Name` = `data.name`.
   - Components: flatten `subcomponents`; ids are the numeric ids as decimal
     strings; a group keeps `Group: true` (skipped by `outputComponents`,
     `checker.go:259`).
   - Component status is translated to the Statuspage vocabulary
     (`under-maintenance` → `under_maintenance`, etc.) so `componentStatus`
     (`checker.go:158`) keeps a single mapping: `operational`,
     `under-maintenance`, `notification` → up; `degraded-performance` → warning;
     `partial-outage`, `major-outage` → down; anything else → error.
   - `Status.Indicator` is computed from the worst **leaf** component
     (`none` / `minor` / `major`), never from `global_is_operational`.
   - `active_incidents`: shape unknown (no sample yet). Decode each entry
     leniently into `map[string]any`, take `name` (or `title`) when it is a string,
     ignore the rest. With no usable incident the message is the existing fallback
     "<page>: <component> is partial outage" (`checker.go:140`).
   - A body that is not this document (no `data.components`, non-JSON, non-200)
     is `StatusError`, never `StatusDown`, as for Statuspage (`checker.go:45`).
4. **Detection** (new `checkvendorstatus/detect.go`), used only when `Format` is
   empty: try the Statuspage summary; if it is not one, GET the root HTML (body
   capped, same HTTP client) and look for `/statuspage/<slug>`; if found, read the
   Uptime.com endpoint. Neither format: `StatusError` with "not a supported status
   page (Statuspage v2 or Uptime.com)".
   - An explicit `Format` means no detection, one request per run.
   - A saved format that no longer matches is `StatusError` with a message telling
     the user to clear `format` to detect again. No silent re-detection (decided).
5. **Write-back** (generic, small): add `ConfigPatch map[string]any` to
   `checkerdef.Result`. After a run (`server/internal/checkworker/worker.go:1656`)
   the worker merges a non-nil patch into the check's stored config. The update is
   conditional: it only sets keys that are still absent from the stored config and
   only if the stored `url` is the one the run used, so it cannot overwrite an edit
   made by the user during the run. A failed patch is logged and retried by the
   next run (detection runs again); it never fails the result. vendor-status
   returns `{format, pageSlug}` when it detected them.
6. **Components lookup** (`ListComponents`, `summary.go:142`;
   handler `server/internal/handlers/checktypes/handler.go:93`): detect the format
   the same way, list leaf components of either format, and return `format` and
   `pageSlug` next to `data` so the form
   (`web/dash0/src/components/checks/form/types/vendor-status.tsx`) puts them in
   the config it submits. Update `openapi.yaml` (`/api/v1/orgs/{org}/checks/vendor-status/components`).
   No visible change in the form.
7. **Docs**: `web/docs/docs/features/check-types.md` (supported formats, the
   `format` field, the "clear `format`" recovery), package comment
   `checker.go:1-3`, `CHANGELOG.md`.

Fixtures and examples use `acme`, never a real vendor name.

Not in this spec: rejecting an unknown `provider` value and reporting an
unsupported page at creation (follow-up spec in the same group), catalog entries
for Uptime.com-hosted vendors.

## Tests

- `checkvendorstatus/uptimecom_test.go` (new, fixture `testdata/uptimecom-acme.json`):
  table over component statuses → check status, each of the six values plus an
  unknown one (error); groups flattened; whole page = worst leaf while
  `global_is_operational` is false with only maintenance (stays up); selected
  component missing → error; non-JSON / missing `data.components` / HTTP 500 →
  error, not down; `active_incidents` with a `name` quoted in the message, with an
  unexpected shape ignored without failing.
- `checkvendorstatus/checker_test.go`: detection with an httptest server serving
  (a) a Statuspage summary, (b) 404 summary + HTML with the slug + ajax JSON,
  (c) neither → error message; `ConfigPatch` returned only when detection ran;
  explicit `format` makes exactly one request (count them); saved `uptime-com`
  against a page that now serves Statuspage → error mentioning `format`.
- `config/validate_test.go`: `format` accepted values, an invalid one rejected;
  `NormalizeURL` with `/statuspage/acme`, `/statuspage/acme/ajax`, and the
  existing `/api/v2/...` cases.
- `checkworker`: a result with `ConfigPatch` sets the absent keys; does not
  overwrite a key already set; is skipped when the stored `url` changed; a nil
  patch touches nothing (positive control: same test with a patch does write).
- `handlers/checktypes`: components lookup on an Uptime.com page returns leaf
  components and `format`.
- `slow_test.go` (`slowtests`): one live Uptime.com-hosted page parses.

## To verify

- How a result from a private-location worker reaches the server: the patch must
  travel with the submitted result, not be applied by a process without database
  access.
- Whether the worker has a check-update path that bumps what the scheduler caches
  (so the next run sees the saved `format`).
- Whether the egress guard used by the components lookup (`handler.go:31`) also
  covers the extra root-HTML request.
