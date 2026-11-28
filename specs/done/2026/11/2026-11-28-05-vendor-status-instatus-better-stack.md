---
model: sonnet
effort: medium
pr: vendor-status-more-formats
automerge: false
---

# vendor-status cannot read status pages hosted by Instatus or Better Stack

## Problem

`vendor-status` reads Statuspage v2 and Uptime.com pages only. Two widely used
hosts expose public JSON on every page (probed 2026-11-28):

**Instatus**
- `{root}/summary.json` → `{"page":{"name":"Acme","url":"…","status":"UP"}}`, plus
  `activeIncidents` / `activeMaintenances` arrays when there are some.
- `{root}/v2/components.json` → `{"components":[{"id":"ck…","name":"API",
  "status":"OPERATIONAL","group":{"id":"…","name":"Core"} | null}]}`.

**Better Stack**
- `{root}/index.json` (served as `text/html`, body is JSON:API):
  `data.attributes.{company_name, aggregate_state}`; `included[]` holds
  `status_page_section`, `status_page_resource` (`attributes.{public_name, status,
  status_page_section_id}`) and `status_report` (`attributes.{title, report_type,
  starts_at, ends_at, affected_resources[{status_page_resource_id, status}]}`).

## Proposal

1. **`instatus`**: one run reads `v2/components.json` (statuses) and, only when the
   result is not up, `summary.json` for the active incident name. Mapping:
   `OPERATIONAL`, `UNDERMAINTENANCE` → up; `DEGRADEDPERFORMANCE` → warning;
   `PARTIALOUTAGE`, `MAJOROUTAGE` → down. The page name is only known from `summary.json`: when that document was not read, messages use the host name.
   Detection: `summary.json` is JSON with `page.status` and no `status.indicator`
   (that is what tells it from Statuspage, whose summary is at another path anyway).
2. **`better-stack`**: one request, `index.json`. Components are the
   `status_page_resource` entries (id = JSON:API id, name = `public_name`).
   Mapping: `operational`, `maintenance` → up; `degraded` → warning; `downtime` →
   down. Incidents: `status_report` with `ends_at == null` and `report_type` not
   `maintenance`, restricted to the watched resources through `affected_resources`.
   Detection: `index.json` decodes with `data.type == "status_page"`. Decode by
   content, not by `Content-Type`.

## How a format is added (same for every spec of this group)

The Uptime.com format (#1099) is the model: `server/internal/checkers/checkvendorstatus/uptimecom.go` (reader that
converts the host's document into the internal `summary`, so `judge` in
`checker.go` is reused), `server/internal/checkers/checkvendorstatus/detect.go:67` (`detect`: first run only, the result
is saved on the check through `Result.ConfigPatch`), `server/internal/checkers/checkvendorstatus/config/config.go:24-48`
(`Format*` constants, `pageSlug`).

For each format below:
- a `Format<Name>` constant accepted by `Validate()`, a `SchemaNotes` mention, the
  regenerated schema (`go generate ./internal/checkers/schemas/...`);
- one reader file and one fixture in `testdata/` (vendor named `acme`, never a real one);
- one detection rule in `detect`, tried after the existing ones, cheapest first,
  and never more requests than needed once `format` is saved (one per run, unless
  stated);
- `errUnsupported` (`detect.go:16`) lists the new host;
- the components lookup (`ListComponents`, `summary.go`) lists its leaf components;
- an unreadable or unrecognised document is `StatusError`, never `StatusDown`; an
  unknown status value is `StatusError`;
- docs `web/docs/docs/features/check-types.md`, `CHANGELOG.md`.

If several specs of this group add detection rules, keep `detect` a table of
`{format, probe}` entries rather than a growing if-chain.

## Tests

- `instatus_test.go`, `betterstack_test.go` (new): table over every status value
  above plus an unknown one (error); whole page = worst component; selected
  component missing → error; non-JSON / wrong document / HTTP 500 → error, not
  down; an open incident is quoted in the message, a closed one is not.
- `checker_test.go`: detection picks each format from an httptest server, returns
  the `ConfigPatch` once, and a saved format makes the expected number of
  requests (count them); a Statuspage page and an Uptime.com page are still
  detected as before (positive controls).
- `config/validate_test.go`: both format values accepted.
- `handlers/checktypes`: components lookup on each format.
- `slow_test.go` (`slowtests`): one live page per format parses.

## To verify

- The full Instatus status vocabulary and the exact keys of `activeIncidents`
  (none was open during the probe).
- The Better Stack status vocabulary (`degraded`, `downtime`, `maintenance` are
  from memory; only `operational` and `resolved` were observed).
