# List incidents

`GET /api/v1/orgs/{org}/incidents`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `checkUid` | query | string | no | Filter by check UID or slug (comma-separated for multiple). At most 100 entries, empty and repeated ones included; more is a 400 VALIDATION_ERROR. Repeated identifiers are looked up once. Also returns the declared incidents covering one of those checks, directly or through its check group. |
| `state` | query | string | no | Filter by state (comma-separated, e.g., "active,resolved") |
| `kind` | query | string | no | Filter by incident kind, comma-separated: "check" (an outage), "degraded" (intermittence or latency) and/or "slo_burn" (an SLO error-budget burn alert), e.g. "check,degraded". Absent or empty means every kind. Any other value answers 400 VALIDATION_ERROR. |
| `cursor` | query | string | no | Opaque keyset cursor; pass the previous response's `pagination.cursor` back verbatim. A cursor that cannot be parsed starts from the first page. With `order=asc` it means "strictly after this row" and the response always carries a cursor for its last row, even on the last page (an empty page returns the cursor it was given), so a consumer stores it and resumes from it later. |
| `order` | query | string | no | Sort order on `(started_at, uid)`. `desc` (default) is newest first. `asc` is oldest first and only returns incidents older than 5 seconds (settle window), so a consumer sees a row at most 5 s late and never skips one. `asc` lists new incidents only: changes to existing incidents (acked, resolved, reopened) are events, follow `GET /events?type=incident&order=asc`. One of: `desc`, `asc`. Default: `"desc"`. |
| `size` | query | integer | no | Results per page (default 20, max 100) Default: `20`. |
| `with` | query | string | no | Comma-separated optional fields to include: "check", "members" (members also adds checkGroupSlug). Both are opt-in — the default response includes neither and costs no extra query for them. |

## Responses

### 200

List of incidents

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of IncidentDetail | no |  |
| `data[].uid` | string (uuid) | no |  |
| `data[].number` | integer (int64) | no | Short per-organization incident reference, rendered as `#42` in the dashboard, Slack and Telegram. Assigned at creation, never reused. |
| `data[].checkUid` | string (uuid) | no | The incident's check. Absent on a declared incident that names no check (`source: declared`). |
| `data[].checkSlug` | string | no |  |
| `data[].checkName` | string | no |  |
| `data[].source` | string | no | Who opened the incident: `check` (the check pipeline, auto-resolved on recovery) or `declared` (a human, from Slack or the API; only a human resolves it). One of: `check`, `declared`. |
| `data[].severity` | string | no | Declared incidents only. One of: `critical`, `major`, `minor`. |
| `data[].postmortem` | string | no | Markdown post-mortem. Returned by the detail endpoint and the post-mortem endpoints only. |
| `data[].postmortemUpdatedAt` | string (date-time) | no |  |
| `data[].postmortemUpdatedBy` | string (uuid) | no |  |
| `data[].kind` | string | no | What the incident is ABOUT: `check` (an outage), `slo_burn` (an error-budget burn-rate alert) or `degraded` (a check that fails intermittently or answers far slower than usual — the target may well be up right now). One of: `check`, `slo_burn`, `degraded`. |
| `data[].state` | string | no | One of: `active`, `resolved`. |
| `data[].startedAt` | string (date-time) | no |  |
| `data[].resolvedAt` | string (date-time) | no |  |
| `data[].escalatedAt` | string (date-time) | no |  |
| `data[].acknowledgedAt` | string (date-time) | no |  |
| `data[].acknowledgedBy` | string (uuid) | no | UID of the SolidPing user credited with the acknowledgment. **Present only when the acker maps to a platform account** — the dashboard, a magic link whose recipient address matches a user, or a linked Telegram chat. A Slack, Discord or phone acknowledgment leaves this null, because those people have no `users` row. Read `acknowledgedByActor` to render an attribution; this field alone says "nobody" for the majority of real acknowledgments. |
| `data[].acknowledgedByActor` | object | no | Resolved, display-ready identity of the acker: a name to render and the channel it came from. Derived from the `users` row when `acknowledgedBy` is set, and from the `incident.acknowledged` event payload otherwise. **Returned by the DETAIL endpoint and by `POST .../ack` only.** The list endpoint omits it — resolving it costs a user lookup and an event lookup per incident, which a 100-row page cannot afford. |
| `data[].acknowledgedByActor.name` | string | yes | Human label to render — the SolidPing user's name or email, or the chat username / email address / phone number recorded on the event. Never empty; falls back to `Unknown` when nothing is recoverable. |
| `data[].acknowledgedByActor.via` | string | no | Channel the action came from. Absent for actions recorded before the channel was captured. One of: `web`, `slack`, `discord`, `telegram`, `email`, `phone`, `manual`, `auto`. |
| `data[].acknowledgedByActor.userUid` | string (uuid) | no | SolidPing user the action is credited to. Absent for chat and phone actors with no platform account. |
| `data[].failureCount` | integer | no |  |
| `data[].flapLevel` | integer | no | The check's flap count at the moment this incident opened or last reopened — a snapshot, not a live value. 0 (omitted) means it opened at the base level, not escalated by the adaptive-recovery flapping layer. |
| `data[].title` | string | no |  |
| `data[].titleI18n` | LocalizedText | no | Recipe of a sentence the server generated (an incident title, an auto-published status-page entry and its updates): a message key and the values it interpolates, so a client renders the sentence in its reader's language. The literal text next to it stays the fallback for an unknown key. Absent once a person wrote or edited the text. |
| `data[].titleI18n.key` | string | yes | Message key, namespaced by producer: `incident.title.*` (`down`, `downUnnamed`, `degradedFailures`, `degradedFailuresAvailability`, `degradedSlow`, `sloFastBurn`, `sloSlowBurn`) or `publication.*` (status-page templates). Example: `"incident.title.down"`. |
| `data[].titleI18n.params` | object | no | Interpolated values. A `publication.*` recipe without `name` stands for an unnamed component. |
| `data[].titleI18n.params.name` | string | no |  |
| `data[].titleI18n.params.failures` | integer | no |  |
| `data[].titleI18n.params.probes` | integer | no |  |
| `data[].titleI18n.params.slow` | integer | no |  |
| `data[].titleI18n.params.thresholdMs` | integer | no |  |
| `data[].titleI18n.params.availability` | number | no | Percentage, rounded to one decimal. |
| `data[].titleI18n.params.rate` | number | no | SLO burn rate, rounded to one decimal. |
| `data[].description` | string | no |  |
| `data[].check` | IncidentCheck | no | Embedded check details for incidents. |
| `data[].check.slug` | string | no |  |
| `data[].check.type` | string | no |  |
| `data[].check.config` | object | no |  |
| `data[].details` | object | no | Snapshot of the failing result captured at incident open/reopen: `failure_reason` (string), `first_result` (object — resultUid/status/region/duration/periodStart/output), and, after a relapse, `last_failure` (same shape as `first_result`). `failureResponse` (object) is present only for HTTP checks with `capture_failure_response` enabled that failed AFTER receiving a response: what the probe saw at the incident's current onset — `url`, `statusLine`, `statusCode`, `headers` (sensitive values replaced with `[redacted]`; request headers are never captured), `body` (16 KiB cap, with `truncated` and the original `contentLength`), `contentType`, `bodyBytes`, `bodySha256`, `binary` (true when only metadata was kept), `capturedAt`, `remoteAddr` and `region`. It is overwritten on reopen, and dropped when the new onset has no capture. **This block is operator-only — it is never serialized onto a status page or a subscriber payload.**. |
| `data[].attachments` | array of IncidentAttachment | no | Evidence blobs attached to this incident (spec 2026-08-21-01). Present on the DETAIL endpoint only — the list endpoint never populates it. Today the only kind is `screenshot`: the image a browser check captured when the incident opened or reopened, for checks with the browser `screenshot` option enabled. Captures are WebP (`image/webp`); read the entry's `mimeType` rather than assuming a format. **Operator-only, exactly like `details`.** Each entry carries a short-lived SIGNED download URL, so it is never serialized onto a status page or a subscriber payload. |
| `data[].attachments[].uid` | string (uuid) | yes | The `files` row uid. |
| `data[].attachments[].kind` | string | yes | Attachment kind. `screenshot` is an image of what a failing browser check's page looked like — WebP today, and `mimeType` is the authority (the server sniffs the stored bytes and accepts `image/png`, `image/jpeg` and `image/webp`); `traceroute` is a JSON MTR-style path capture (`nettrace.Capture`: mode, hops with address/PTR/loss and min/avg/max RTT) taken after a network-reachability failure opened the incident. Fetch and parse the JSON from `downloadUrl` — it is never inlined into this payload. One of: `screenshot`, `traceroute`. |
| `data[].attachments[].name` | string | yes |  |
| `data[].attachments[].mimeType` | string | yes | Content type as SNIFFED at write time from the bytes themselves, not as declared by the uploader. |
| `data[].attachments[].size` | integer (int64) | yes |  |
| `data[].attachments[].downloadUrl` | string | yes | RELATIVE, short-lived signed URL (`/pub/files/<uid>?exp=…&sig=…`). Relative so it resolves against whichever host served the dashboard — SolidPing answers on several. Re-signed on every fetch of the incident; do not cache it. |
| `data[].attachments[].createdAt` | string (date-time) | yes |  |
| `data[].attachments[].capturedAt` | string (date-time) | no | When the probe took the capture. For a screenshot this is a moment AFTER failure detection, not the failing frame itself; for a traceroute it is when the sweep STARTED, which is always after the failing result was already reported. |
| `data[].attachments[].region` | string | no | Probing region, stamped server-side from the persisted result row. |
| `data[].attachments[].checkUid` | string (uuid) | no |  |
| `data[].attachments[].trigger` | string | no | What caused the capture to be kept. One of: `incident-open`, `incident-reopen`, `agent-upload`. |
| `data[].targets` | array of IncidentTarget | no | The checks and check groups a declared incident covers. Present on every declared incident, absent on the others. |
| `data[].targets[].uid` | string (uuid) | yes |  |
| `data[].targets[].checkUid` | string (uuid) | no |  |
| `data[].targets[].checkSlug` | string | no |  |
| `data[].targets[].checkName` | string | no |  |
| `data[].targets[].checkGroupUid` | string (uuid) | no |  |
| `data[].targets[].checkGroupSlug` | string | no |  |
| `data[].targets[].checkGroupName` | string | no |  |
| `pagination` | CursorPagination | no |  |
| `pagination.total` | integer | no |  |
| `pagination.cursor` | string | no | Cursor for next page (empty if no more results) |
| `pagination.size` | integer | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
