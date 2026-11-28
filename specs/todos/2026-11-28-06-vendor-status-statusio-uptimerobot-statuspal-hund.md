---
model: sonnet
effort: medium
pr: vendor-status-more-formats
automerge: false
---

# vendor-status cannot read pages hosted by Status.io, UptimeRobot, Statuspal or Hund

## Problem

Four more hosted status page products. As with Uptime.com, the JSON is keyed by a
page identifier that has to be found in the page HTML first (probed 2026-11-28):

- **Status.io**: the HTML contains `statuspage_id: "<24 hex>"`; the public API is
  `https://api.status.io/1.0/status/<id>` (`result.status_overall.status_code`,
  `result.status[]` components with `id`, `name`, `status_code`, and
  `result.incidents[]`). Codes: 100 operational, 200 planned maintenance,
  300 degraded performance, 400 partial disruption, 500 service disruption,
  600 security event.
- **UptimeRobot** public pages: the HTML contains
  `pspApiPath = '{root}/api/getMonitorList/<key>'`; that URL returns the monitors
  with their state; `{root}/api/getEventFeed/<key>` returns announcements.
- **Statuspal**: API `https://statuspal.eu/api/v2/status_pages/<subdomain>/summary`
  (`.io` for the US region). A wrong subdomain answers 404 JSON.
- **Hund**: Rails app, no JSON endpoint confirmed.

## Proposal

1. **`status-io`**: `pageSlug` holds the page id (validate `^[0-9a-f]{24}$`).
   Mapping: 100, 200 → up; 300 → warning; 400, 500, 600 → down. Components are
   `result.status[]` (and their `containers` when a component has locations:
   component status = worst container). One request per run, to `api.status.io`.
2. **`uptimerobot`**: `pageSlug` holds the page key. Each monitor is a component.
   Mapping: up → up; paused / not checked → up; down → down; a "seems down" or
   degraded state → warning. One request per run.
3. **`statuspal`**: `pageSlug` holds the subdomain, plus the API host found at
   detection. Services (nested `children` flattened) are components; mapping by
   `current_incident_type`: none, `scheduled` → up; `minor` → warning; `major` →
   down.
4. **`hund`**: only if a public JSON document is confirmed (see To verify).
   Otherwise leave it out and say so in the PR body: no HTML scraping.
5. Detection: one GET of the root HTML (already done for Uptime.com,
   `detect.go:115` `findSlug`), then one regexp per host on that same body. Do not
   fetch the HTML once per host.
6. **Egress**: `status-io` and `statuspal` call a host that is not the check's
   `url`. The request must go through the same guarded HTTP client, and the API
   host is a constant (or one of two constants for Statuspal), never taken from
   the page.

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

- One `<format>_test.go` per format: table over every status value plus an
  unknown one (error); worst component wins; missing selected component → error;
  wrong document / HTTP 500 → error, not down.
- `detect` tests: the identifier is extracted from an HTML fixture of each host;
  an identifier that fails its pattern is rejected (it ends up in a request URL);
  the HTML is fetched once whatever the number of hosts tried (count requests).
- `config/validate_test.go`: format values, `pageSlug` patterns per format.
- `slow_test.go` (`slowtests`): one live page per format.

## To verify

- Status.io: the API path and the JSON keys above are from its public
  documentation as remembered, not from a call made during the probe.
- UptimeRobot: the JSON keys of `getMonitorList` and its state values.
- Statuspal: the summary document keys; which pages are on `.eu` vs `.io`, and
  how a custom domain reveals its subdomain.
- Hund: whether any public JSON exists (`/state.json` answers 404).

## Open questions

- Status.io code 600 "security event": down or warning? Recommended: down.

## Resolved open questions

- Status.io code 600 "security event" maps to down. (autopilot: recommended answer)
