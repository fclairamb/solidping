---
model: sonnet
effort: medium
---

# Export the audit log over a period as a CSV or NDJSON file

GitHub Issue: https://github.com/fclairamb/solidping/issues/1435

## Source

Florent filed #1435 (labels `feature`, `iso27001`): auditors ask for an extract of the
audit log over a period (ISO 27001 Annex A 8.15, logging). Today the trail can only be read
in the dashboard (Organization → Audit) or paged through `GET /api/v1/orgs/:org/events`
(`since` / `until` / `cursor`, 100 rows max per page), so handing a file to an auditor means
scripting against the API. Asked for:

- an **Export** button on the Audit page that exports the current filters as CSV and NDJSON;
- the same endpoint answering `Accept: text/csv` / `application/x-ndjson` or a `format`
  parameter, **streamed** so a full year never sits in memory;
- columns: time (UTC, RFC 3339), event type, category, actor (user / token / system),
  target, changed fields, IP, user agent; before→after values only where the log already
  shows them (redaction unchanged);
- the export is itself an audit event (who exported which range);
- docs in `features/audit-log.md`.

Live SIEM streaming is #1431, out of scope here.

## Problem

There is no bulk read of the trail. What exists:

- `server/internal/handlers/events/handler.go:31` `ListEvents` parses every Audit-page
  filter (`eventType`, `type` family prefixes, `actorUserUid`, `targetUid`, `targetType`,
  `target`, `sourceIp`, `since`, `until`, `cursor`, `order`), caps the page at 100
  (`base.ParsePageLimit(query, 20, 100)`, line 117) and always writes JSON.
- `server/internal/handlers/events/service.go:157` `ListEvents` holds the visibility rules
  the export must keep, unchanged: non-admins get `ExcludeEventTypePrefixes =
  RestrictedEventTypePrefixes` plus their own failed sign-ins only (line 186), the
  `sourceIp` filter is honored for admins only (line 202), and `toResponse` (line 285)
  withholds `sourceIp` / `userAgent` from non-admins. `renderPage` (line 254) resolves actor
  and target names per page, which is what a streamed export can reuse batch by batch.
- `server/internal/middleware/timeout.go:33` `RequestTimeout` aborts any `/api/v1/orgs/...`
  request not in `isExcluded` (`middleware/ratelimit.go:196`): a year-long export would be
  cut at the request timeout halfway through the body.
- Precedent for the file format: `server/internal/handlers/accessreview/csv.go` (CSV with an
  RFC 3339 UTC header row and `neutralize` against spreadsheet formula injection) and
  `accessreview/handler.go:28` (`?format=csv`, `Content-Disposition: attachment`).
- Front: `web/dash0/src/routes/orgs/$org/organization.audit.tsx:205` keeps the filters in
  the URL search (`family`, `actor`, `range`, `targetType`, `target`, `ip`) and maps the
  range to `sinceHours` (line 221); there is no export control.
- Docs: `web/docs/docs/features/audit-log.md` § *Reading it through the API* (line 115) only
  describes paging.

## Why a spec

- A new or changed API endpoint (new `format` / content negotiation, OpenAPI change in
  `server/internal/app/openapi/openapi.yaml`).
- A new event type (`org.audit_log.exported`).
- Fix plus test well over ~4 files / ~150 lines (handler, service streaming, CSV/NDJSON
  writers, timeout exclusion, front button, i18n, docs, tests).
- Correctness hinges on authorization scope: the export must not widen what a non-admin can
  read, and must keep the `sourceIp` oracle closed.

## Proposal

### API

`GET /api/v1/orgs/:org/events/export` (a separate path rather than an overload of the paged
`/events`, so the timeout / rate-limit exclusions can match a path, and the JSON page shape
of `/events` stays untouched):

- Same filters as `ListEvents` (`eventType`, `type`, `actorUserUid`/`actorUid`, `targetUid`,
  `targetType`, `target`, `sourceIp`, `since`, `until`); factor the parsing out of
  `ListEvents` into a shared `parseFilters(query) (ListEventsOptions, error)` so the two
  cannot drift. No `cursor` / `limit`.
- `format=csv|ndjson` (required unless the `Accept` header is `text/csv` or
  `application/x-ndjson`; `format` wins when both are given; anything else → 400
  `VALIDATION_ERROR`).
- `since` required, `until` defaults to now; `until - since` ≤ 366 days → 400 otherwise.
- Ordered oldest first (`created_at, uid` ascending): what an auditor reads.
- `Content-Type: text/csv; charset=utf-8` or `application/x-ndjson`,
  `Content-Disposition: attachment; filename="audit-log-<org>-<since>-<until>.<ext>"`
  (dates `YYYYMMDD`).
- Streamed: the service walks the filter with the existing keyset cursor in batches of 500,
  runs `renderPage` on each batch (same actor/target resolution, same `isAdmin` redaction),
  writes and flushes (`http.Flusher`) after each batch. Memory is one batch. Stop when the
  request context is cancelled (client gone).
- An error after the first byte cannot become a JSON error anymore: log it and abort the
  connection (truncated file) rather than appending garbage; before the first byte, the usual
  error responses apply.
- Add `/events/export` to the request-timeout exemption (`isExcluded` covers both the timeout
  and the rate limits; if exempting it from the rate limit is unwanted, give the timeout its
  own suffix check). Keep it under `orgGroup` (RequireAuth + RequireOrgAccess), any member
  role, the visibility gate doing the rest exactly as for `/events`.

### Rows

One row per event, the same rendered `EventResponse` the page shows:

- **NDJSON**: one `EventResponse` JSON object per line (the `/events` item shape, so a
  consumer of the API reads both the same way), plus `category` (the family prefix of
  `eventType`, before the first `.`).
- **CSV** header: `time, event_type, category, actor_type, actor_uid, actor_name,
  actor_email, target_type, target_uid, target_name, changed_fields, source_ip, user_agent,
  event_uid, incident_uid, check_uid, payload`.
  - `time`: `created_at` in UTC, RFC 3339.
  - `actor_type`: as stored (`models.ActorType`: `user`, `api_token`, `service`, `system`).
  - `target_*`: from `payload.target_type` / `target_uid` / `target_name` (the
    `targetUserName` for `member.*` rows), the fields the Audit page already reads.
  - `changed_fields`: the `payload` changed-field list the page already displays (see
    `organization.audit.tsx:203`), `;`-joined.
  - `source_ip` / `user_agent`: empty for non-admins, as in the API.
  - `payload`: the redacted payload as compact JSON, which carries the before→after values
    wherever the log already records them and nowhere else (no new redaction rule).
  - Every cell through a `neutralize` helper; move `accessreview`'s `neutralize` into a
    shared package (e.g. `internal/csvsafe`) rather than copying it.

### Audit event

`org.audit_log.exported` (new `models.EventType`, family `org`, actor = caller), recorded via
`audit.NewEvent` when the export starts (before the first byte, so an aborted download is
still on the trail). Payload: `format`, `since`, `until`, and the filters given (`type`,
`event_type`, `actor_user_uid`, `target_type`, `target`; `source_ip` only when it was
honored). No row count (unknown at start). Add it to the event-type lists the Audit page and
docs enumerate, and to the i18n labels of the event display.

### Front

On `organization.audit.tsx`, in the filter bar, an **Export** dropdown button
(`data-testid="audit-export-button"`) with two items, **CSV** (`audit-export-csv`) and
**NDJSON** (`audit-export-ndjson`). It builds the export URL from the current search
(`family`→`type`, `actor`→`actorUserUid`, `targetType`, `target`, `ip`→`sourceIp`, the range
→ `since` = now − range, `until` = now; "all" range → the last 366 days) and downloads it with
the auth header through the existing API client (fetch → blob → object URL), since a bare
link would not carry the bearer token. Disabled with a spinner while downloading; a toast on
error. i18n keys in `events:audit.export.*` for every locale the app ships.

### Docs

`web/docs/docs/features/audit-log.md`: a § *Exporting for an audit* (button, formats,
columns, 366-day window, the export is itself audited, redaction identical to the API), and
the endpoint in the API reference (`server/internal/app/docsres/api/` is generated: run the
docs build the repo's `CLAUDE.md` names, don't edit generated files by hand). OpenAPI entry
for `/orgs/{org}/events/export`.

### Tests

- Handler/service (Go, against the test DB): CSV and NDJSON bodies for a seeded set;
  ascending order; more than one batch (seed > 500 or lower the batch size via an option);
  a non-admin export excludes the restricted families, blanks `source_ip`/`user_agent` and
  ignores `sourceIp`; `format` validation; window > 366 days → 400; missing `since` → 400;
  the `org.audit_log.exported` event is recorded with the filters; formula-injection cell is
  neutralized.
- Middleware: `/api/v1/orgs/x/events/export` is exempt from the request timeout.
- Playwright: the Export button exists on the Audit page, the CSV item triggers a download
  whose first line is the header.

## Open questions

1. **Window cap.** Recommended: 366 days per export (a full year, the issue's case; bigger
   ranges are several files). Trade-off: no cap means one request can scan the whole table;
   a smaller cap annoys the auditor case.
2. **Rate limit.** Recommended: keep the export under the normal per-user rate limit (one
   request per export, so it does not hurt) and exempt it only from the request timeout.

## Resolved open questions

1. **Window cap.** Cap one export at 366 days; a larger range is rejected with a 400 validation error on `until`/`since`. (autopilot: recommended answer)
2. **Rate limit.** Keep the export under the normal per-user rate limit; exempt it only from the request timeout. (autopilot: recommended answer)

## Closing the issue

This spec closes #1435. The implementing PR body **must** carry a `Closes #1435` line so the
squash-merge closes it. When the spec is archived to `specs/done/`, verify the issue is
closed and, if the merge did not close it, close it by hand:

    gh issue close 1435 --comment "Implemented by <PR or commit>; spec: <archived spec path>"
