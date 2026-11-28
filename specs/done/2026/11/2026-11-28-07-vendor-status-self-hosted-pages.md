---
model: sonnet
effort: medium
pr: vendor-status-more-formats
automerge: false
---

# vendor-status cannot read self-hosted status pages (Uptime Kuma, Cachet, Gatus)

## Problem

Partners and suppliers often publish a self-hosted status page. Three common
tools expose public JSON (probed 2026-11-28 for Cachet and Gatus):

- **Cachet**: `{root}/api/v1/components` →
  `{"meta":{"pagination":…},"data":[{"id":1,"name":"API","status":1,
  "status_name":"Operational","group_id":0,"enabled":true}]}`; open incidents at
  `{root}/api/v1/incidents`. Status: 1 operational, 2 performance issues,
  3 partial outage, 4 major outage.
- **Gatus**: `{root}/api/v1/endpoints/statuses` →
  `[{"name":"api","group":"core","key":"core_api","results":[{"status":200,
  "success":true,"conditionResults":[…],"timestamp":"…"}]}]`.
- **Uptime Kuma**: a status page lives at `{root}/status/<slug>`; JSON at
  `{root}/api/status-page/<slug>` (groups and monitors, incident) and
  `{root}/api/status-page/heartbeat/<slug>` (`heartbeatList[<monitorId>]`, last
  entry `status`: 0 down, 1 up, 2 pending, 3 maintenance).

## Proposal

1. **`cachet`**: components from `api/v1/components` (follow pagination, cap at
   `maxOutputComponents`), disabled ones skipped. Mapping: 1 → up; 2 → warning;
   3, 4 → down. One request per run; incidents fetched only when not up.
2. **`gatus`**: each endpoint is a component, id = `key`. Status from the last
   element of `results`: `success` true → up, false → down. No warning level.
3. **`uptime-kuma`**: `pageSlug` holds the page slug; `NormalizeURL`
   (`config/validate.go`) strips a `/status/<slug>` suffix and keeps the slug, as
   it does for `/statuspage/<slug>`. Two requests per run (page for names,
   heartbeat for states). Mapping: 1, 3 → up; 2 → warning; 0 → down. A URL
   without a slug uses `default`.
4. Detection order after the hosted formats: Gatus, Cachet, Uptime Kuma (each is
   one request that 404s quickly on other software).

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

- `cachet_test.go`, `gatus_test.go`, `uptimekuma_test.go`: table over every
  status value plus an unknown one (error); worst component wins; missing
  selected component → error; wrong document / HTTP 500 → error, not down.
  Cachet: two pages of components are both read; a disabled component is ignored.
  Gatus: an endpoint with an empty `results` is an error for that component, not up.
  Uptime Kuma: a monitor with no heartbeat is an error, not up.
- `config/validate_test.go`: format values; `NormalizeURL` with `/status/acme`.
- `checker_test.go`: detection of each format; request count with a saved format.

## To verify

- Uptime Kuma document keys (not probed: no public instance was at hand); a
  `slowtests` case needs a container or can be left out.
- Cachet 3.x: whether `/api/v1/components` is unchanged (the probe hit a 2.x demo).

## Open questions

- Uptime Kuma "pending" (2): warning or up? Recommended: warning.

## Resolved open questions

- Uptime Kuma "pending" (2) maps to warning. (autopilot: recommended answer)
