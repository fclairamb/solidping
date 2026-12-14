# Results, Incidents & Events

Check results, incident lifecycle and actions, the org-wide audit event stream,
and the live-update WebSocket.

## Results

### GET /api/v1/orgs/:org/results
List monitoring results across checks. Auth: required

Query parameters:
- `checkUid` - comma-separated check UIDs or slugs
- `checkType` - comma-separated check types
- `status` - comma-separated: `up`, `down`, `unknown`
- `region` - comma-separated regions
- `periodType` - comma-separated period types
- `periodStartAfter` - RFC3339 timestamp, filters on `period_start >= value`
- `periodEndBefore` - RFC3339 timestamp. **Despite the name it filters on
  `period_start < value`, not on `period_end`** — an aggregated bucket that
  starts inside the window and ends outside it IS returned. That is deliberate
  and charting depends on it: a partially visible bucket should still be drawn.
  For raw rows the distinction is immaterial (their period is a single probe).
- `with` - comma-separated optional fields
- `cursor` - pagination cursor
- `limit` - page size (default 100, max 1000). Also accepts `?size=` as a deprecated alias.

### The raw-tier clamp and the `window` object

Both useful indexes on `results` are partial and split on
`period_type = 'raw'`, so ask for one side of that split per request — a single
request naming raw *and* a rollup tier is served by neither index and
sequentially scans the largest table in the system.

A **raw-only** request (`periodType=raw`) is additionally clamped server-side:
`periodStartAfter` is moved forward to the raw-retention boundary
(`performance.aggregation_retention_raw_hours`, plus a small lag margin) when
the caller asked for more. Nothing is lost — the aggregation job compacts a
bucket and deletes its source raw rows in the same transaction, so raw older
than the boundary does not exist. A mixed or unfiltered request is **not**
clamped: it also selects rollup rows, whose retention is months.

Every response carries a top-level `window` object alongside `data` and
`pagination`, reporting the window that actually ran:

```json
{ "data": [], "pagination": { "size": 0 },
  "window": { "periodStartAfter": "2026-08-21T10:00:00Z", "clamped": true } }
```

`clamped: false` is emitted too, so a client can tell a clamp from a genuinely
empty range and size a follow-up request instead of guessing.

`pagination` on this endpoint carries only `cursor` and `size` — **no `total`**.
`results` is the largest table in the system; an unbounded `COUNT(*)` scoped to
an organization on every page load can scan tens of millions of rows, so this
endpoint is cursor-only. Page forward by passing the previous response's
`pagination.cursor` back as the `cursor` query parameter; an empty (or absent)
`cursor` means there is no next page. Contrast with incidents below, which
returns a real `pagination.total` from a bounded query.

A single result is fetched through the check-scoped route
`GET /api/v1/orgs/:org/checks/:check/results/:uid` — see [checks.md](checks.md).

### DELETE /api/v1/orgs/:org/checks/:checkUid/results
Reset the history of a check before a date (issue #1211). Auth: org admin
(`RequireOrgAdmin` route chain).

Query parameters:
- `before` (required) - RFC 3339 date; a future date means now
- `dryRun` - `true` computes the outcome and deletes nothing

Deletes in one transaction (`db.ResetCheckHistory`, shared by both engines):
the results starting before the effective date (raw and rollups), and the
check's incidents resolved before it (soft delete) with their publications and
threaded status updates (soft delete) and their timeline events. The effective
date is `before` moved to the end of any rollup bucket it falls inside, until
none straddles it. After the commit, the archive files of the deleted hour, day
and month buckets are deleted (best effort, when the archive is on) and a
`check.history_reset` event is written. `checks.status` is not touched.

Response: `{checkUid, before, effectiveBefore, deletedResults,
deletedIncidents, deletedPublications, dryRun}`.

## Incidents

### GET /api/v1/orgs/:org/incidents
List incidents. Auth: required

Query parameters:
- `checkUid` - comma-separated check UIDs
- `state` - comma-separated states (e.g., `open`, `resolved`)
- `kind` - comma-separated incident kinds: `check` (outage), `degraded`,
  `slo_burn` (e.g. `?kind=check,degraded`). Absent or empty means every kind;
  any other value answers `400 VALIDATION_ERROR`
- `since` - RFC3339 timestamp
- `until` - RFC3339 timestamp
- `with` - comma-separated: `check`, `members` (`members` also adds `checkGroupSlug`;
  both are opt-in — omitted by default, and the default response costs zero extra
  member/group queries)
- `cursor` - opaque keyset cursor over `(started_at, uid)`; hand back `pagination.cursor`
  verbatim. An unparseable cursor (including the bare UIDs older versions handed out)
  starts from the first page. With `order=asc` it means "strictly after this incident".
- `order` - `desc` (default, newest first) or `asc` (oldest first). `asc` always returns
  `pagination.cursor` for the last row, even on the last page, and an empty page returns
  the cursor it was given: store it and resume from it. Incidents younger than 5 s are held
  back (settle window), so a consumer sees one at most 5 s late and never skips one.
  `asc` lists **new** incidents; changes to existing ones (acked, resolved, reopened) are
  events: follow `GET /events?type=incident&order=asc` for the full lifecycle.
- `limit` - page size (default 20, max 100). Also accepts `?size=` as a deprecated alias.

`pagination.total` is the count of incidents matching the request's filters
(state, `kind`, `checkUid`, `since`/`until`, `hideSuppressed`, `causedByIncidentUid`),
ignoring `limit`/`cursor` — not the org-wide incident count.

### GET /api/v1/orgs/:org/incidents/:uid
Get a single incident. Auth: required

Query parameters:
- `with` - comma-separated: `check`, `members` (`members` also adds `checkGroupSlug`)

Response extra (detail endpoint only): `attachments[]` — the incident's stored
evidence blobs (spec 2026-08-21-01). Today the only kind is `screenshot`: the
image a browser check with `screenshot: true` captured when this incident
opened or reopened — WebP today, and `mimeType` is the authority (the store
sniffs the bytes and accepts PNG, JPEG or WebP). Each entry carries `uid`, `kind`, `name`, `mimeType`, `size`,
`createdAt`, `capturedAt`, `region`, `checkUid`, `trigger`, and a **relative,
short-lived signed** `downloadUrl` (`/pub/files/<uid>?exp=…&sig=…`) — relative
so it resolves against whichever host served the client, re-signed on every
fetch, so do not cache it.

The LIST endpoint never populates `attachments`: signing a URL per attachment
per incident across a whole page is work nobody asked for, and the list view has
nowhere to show one.

Like `details`, this block is **operator-only** and is never serialized onto a
status page or a subscriber payload.

### GET /api/v1/orgs/:org/incidents/:uid/events
List events for a specific incident. Auth: required

Query parameters:
- `cursor` - pagination cursor
- `limit` - page size (default 20, max 100). Also accepts `?size=` as a deprecated alias.

## Incident actions

All require auth except the magic-link acknowledgement.

### POST /api/v1/orgs/:org/incidents/:uid/ack
Acknowledge the incident — stops the escalation ladder. Auth: required

### POST /api/v1/orgs/:org/incidents/:uid/unack
Remove an acknowledgement, resuming escalation. Auth: required

### POST /api/v1/orgs/:org/incidents/:uid/snooze
Suppress notifications for a bounded period. Auth: required

### POST /api/v1/orgs/:org/incidents/:uid/unsnooze
Cancel a snooze. Auth: required

### POST /api/v1/orgs/:org/incidents/:uid/resolve
Manually resolve the incident. Auth: required

### GET /api/v1/orgs/:org/incidents/:uid/ack
**Public** one-click acknowledgement from a signed magic link embedded in
notification emails and messages. The signature in the query string is the
credential; there is no session. Returns an **HTML** confirmation page rather
than JSON, since it is opened directly in a browser or mail client.

### POST /api/v1/orgs/:org/incidents/:uid/comments
Add a free-text comment to an incident's timeline. Auth: required.

Creates an append-only `incident.comment` event authored by the calling user
(`source: "web"`) and returns it. Comments also arrive from Slack thread
replies (`source: "slack"`, with Slack author attribution in the payload) and
are read back through `GET …/incidents/:uid/events`. Append-only — no edit or
delete.

Request body:
```json
{ "text": "restarting the pod" }
```
- `text` - comment body, plain text, non-empty after trimming, max 4096 bytes.

Returns `201 Created` with the created event (events-list shape: `uid`,
`incidentUid`, `checkUid`, `eventType`, `actorType`, `actorUid`, `payload`,
`createdAt`). The `payload` carries `text` and `source`. Errors: `400` empty /
over-length text, `404` unknown org or incident.

Incident **notification** history (which routes fired, and when) lives in
[notifications.md](notifications.md).

## Events

### GET /api/v1/orgs/:org/events
List events across the organization. Auth: required

This is also the **audit trail** endpoint — see
[the event catalogue](events-catalogue.md) for every type it can return, what
each payload carries, and the redaction rules.

Query parameters:
- `eventType` - comma-separated event types, matched **exactly**
- `type` - comma-separated event-type **families** (prefixes), e.g.
  `?type=auth,member`. Distinct from `eventType`: `auth` is not a type.
- `actorUserUid` - filter to the events one user caused (`actorUid` is accepted
  as an alias)
- `targetType` / `targetUid` - filter by the acted-on object's kind or exact
  identity (payload predicates: the target is polymorphic, so it lives in
  `payload`)
- `target` - free-text: an exact `target_uid` OR a case-insensitive substring
  of the captured `target_name`. This is what the dashboard's "target name or
  UID" box sends
- `sourceIp` - filter by client address. **Admin/owner only**, and silently
  ignored for anyone else rather than rejected — honouring it for a caller who
  cannot see the column would turn the filter into an oracle for it.
- `checkUid` - filter by check UID
- `incidentUid` - filter by incident UID
- `since` / `until` - RFC3339 bounds (`since` inclusive, `until` exclusive)
- `cursor` - pagination cursor. Opaque keyset cursor over
  `(created_at, uid)`; hand back `pagination.cursor` verbatim. An unparseable
  cursor is ignored (first page) rather than rejected.
- `order` - `desc` (default, newest first) or `asc` (oldest first on `(created_at, uid)`;
  the cursor then means "strictly after this event"). `asc` always returns
  `pagination.cursor` for the last row, even on the last page, and an empty page returns
  the cursor it was given. Events younger than 5 s are held back (settle window): a consumer
  sees an event at most 5 s late, never skips one. `since` / `until` combine with `cursor`.
  Also accepted on `/checks/:uid/events` and `/incidents/:uid/events`.
- `limit` - page size (default 20, max 100). Also accepts `?size=` as a deprecated alias.

Response items carry `uid`, `eventType`, `actorType`
(`system` | `user` | `api_token` | `service`), `actorUid` plus the resolved
`actorName` / `actorEmail`, `payload`, `createdAt`, and — **for org admins and
owners only** — `sourceIp` and `userAgent`.

**Visibility:** the `auth.*` family is returned to org admins/owners (and super
admins) only. The gate is a server-side filter exclusion, so it holds for an
unfiltered listing, for `?type=auth`, and for `?eventType=auth.login_succeeded`
alike. `sourceIp` / `userAgent` are withheld from non-admins on every event.

### GET /api/v1/orgs/:org/events/ws
Live update hint WebSocket (v2 — per-entity subscriptions; superseded the v1
SSE stream endpoint). Not modelable in OpenAPI (WebSocket); full protocol —
handshake, message table, close codes — documented in prose at
`solidping-docs/docs/features/live-updates.md`. Summary:

- Registered **outside** the standard auth middleware (browsers can't send
  headers at WS-upgrade time): authenticates in-handler **before** the
  upgrade, via `Authorization: Bearer` header, a `bearer.<jwt>`
  `Sec-WebSocket-Protocol` entry (the SPA's transport — offered alongside
  `solidping.v2`, which the server negotiates back), or the `access_token`
  cookie, in that order. A bad/missing token is an HTTP `401` (no upgrade,
  no in-band auth message). Non-members close `4403`; mid-connection token
  expiry closes `4401`; `SP_REALTIME_ENABLED=false` closes `4404`.
- **Default-silent**: a connection receives nothing until it sends
  `{"type":"subscribe","entity":...}` — `check` (+ `uid`) for one check, or
  `checks`/`incidents`/`events`/`jobs` for the matching org-wide collection.
  Server replies `subscribed` (idempotent on duplicates), then `update`
  frames (`{"entity":...,"uid":...,"kinds":[...]}`) as matching hints arrive,
  plus a `resync` after any bus transport gap.
- Same delivery philosophy as v1: best-effort, hint-only (no data over the
  socket), coalesced high-volume kinds (≤1/org/sec/instance; a burst over 64
  distinct check uids in one window collapses to a wildcard), immediate
  status/incident transitions, lazy client fallback poll, PgBouncer
  session-mode requirement for LISTEN.
- Config knobs: `SP_REALTIME_FLUSH_INTERVAL` (1s), `SP_REALTIME_PING_INTERVAL`
  (25s), `SP_REALTIME_MAX_CONNECTIONS` (1000/instance),
  `SP_REALTIME_AUTH_GRACE` (5s), `SP_REALTIME_MAX_SUBSCRIPTIONS_PER_CONNECTION`
  (512/connection).
