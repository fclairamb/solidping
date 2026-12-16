# Draft an incident's post-mortem from its timeline

`POST /api/v1/orgs/{org}/incidents/{uid}/postmortem/draft`

Drafts the post-mortem of a resolved incident from its event timeline (start, acknowledgment, escalations, comments, updates, resolution, duration, affected check), with empty Root cause, Impact and Action items sections, and saves it. When a post-mortem already exists it is returned untouched with 200; a new draft answers 201.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | Incident UID |

## Responses

### 200

A post-mortem already existed; returned untouched

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string (uuid) | no |  |
| `number` | integer (int64) | no | Short per-organization incident reference, rendered as `#42` in the dashboard, Slack and Telegram. Assigned at creation, never reused. |
| `checkUid` | string (uuid) | no | The incident's check. Absent on a declared incident that names no check (`source: declared`). |
| `checkSlug` | string | no |  |
| `checkName` | string | no |  |
| `source` | string | no | Who opened the incident: `check` (the check pipeline, auto-resolved on recovery) or `declared` (a human, from Slack or the API; only a human resolves it). One of: `check`, `declared`. |
| `severity` | string | no | Declared incidents only. One of: `critical`, `major`, `minor`. |
| `postmortem` | string | no | Markdown post-mortem. Returned by the detail endpoint and the post-mortem endpoints only. |
| `postmortemUpdatedAt` | string (date-time) | no |  |
| `postmortemUpdatedBy` | string (uuid) | no |  |
| `kind` | string | no | What the incident is ABOUT: `check` (an outage), `slo_burn` (an error-budget burn-rate alert) or `degraded` (a check that fails intermittently or answers far slower than usual — the target may well be up right now). One of: `check`, `slo_burn`, `degraded`. |
| `state` | string | no | One of: `active`, `resolved`. |
| `startedAt` | string (date-time) | no |  |
| `resolvedAt` | string (date-time) | no |  |
| `escalatedAt` | string (date-time) | no |  |
| `acknowledgedAt` | string (date-time) | no |  |
| `acknowledgedBy` | string (uuid) | no | UID of the SolidPing user credited with the acknowledgment. **Present only when the acker maps to a platform account** — the dashboard, a magic link whose recipient address matches a user, or a linked Telegram chat. A Slack, Discord or phone acknowledgment leaves this null, because those people have no `users` row. Read `acknowledgedByActor` to render an attribution; this field alone says "nobody" for the majority of real acknowledgments. |
| `acknowledgedByActor` | object | no | Resolved, display-ready identity of the acker: a name to render and the channel it came from. Derived from the `users` row when `acknowledgedBy` is set, and from the `incident.acknowledged` event payload otherwise. **Returned by the DETAIL endpoint and by `POST .../ack` only.** The list endpoint omits it — resolving it costs a user lookup and an event lookup per incident, which a 100-row page cannot afford. |
| `acknowledgedByActor.name` | string | yes | Human label to render — the SolidPing user's name or email, or the chat username / email address / phone number recorded on the event. Never empty; falls back to `Unknown` when nothing is recoverable. |
| `acknowledgedByActor.via` | string | no | Channel the action came from. Absent for actions recorded before the channel was captured. One of: `web`, `slack`, `discord`, `telegram`, `email`, `phone`, `manual`, `auto`. |
| `acknowledgedByActor.userUid` | string (uuid) | no | SolidPing user the action is credited to. Absent for chat and phone actors with no platform account. |
| `failureCount` | integer | no |  |
| `flapLevel` | integer | no | The check's flap count at the moment this incident opened or last reopened — a snapshot, not a live value. 0 (omitted) means it opened at the base level, not escalated by the adaptive-recovery flapping layer. |
| `title` | string | no |  |
| `titleI18n` | LocalizedText | no | Recipe of a sentence the server generated (an incident title, an auto-published status-page entry and its updates): a message key and the values it interpolates, so a client renders the sentence in its reader's language. The literal text next to it stays the fallback for an unknown key. Absent once a person wrote or edited the text. |
| `titleI18n.key` | string | yes | Message key, namespaced by producer: `incident.title.*` (`down`, `downUnnamed`, `degradedFailures`, `degradedFailuresAvailability`, `degradedSlow`, `sloFastBurn`, `sloSlowBurn`) or `publication.*` (status-page templates). Example: `"incident.title.down"`. |
| `titleI18n.params` | object | no | Interpolated values. A `publication.*` recipe without `name` stands for an unnamed component. |
| `titleI18n.params.name` | string | no |  |
| `titleI18n.params.failures` | integer | no |  |
| `titleI18n.params.probes` | integer | no |  |
| `titleI18n.params.slow` | integer | no |  |
| `titleI18n.params.thresholdMs` | integer | no |  |
| `titleI18n.params.availability` | number | no | Percentage, rounded to one decimal. |
| `titleI18n.params.rate` | number | no | SLO burn rate, rounded to one decimal. |
| `description` | string | no |  |
| `check` | IncidentCheck | no | Embedded check details for incidents. |
| `check.slug` | string | no |  |
| `check.type` | string | no |  |
| `check.config` | object | no |  |
| `details` | object | no | Snapshot of the failing result captured at incident open/reopen: `failure_reason` (string), `first_result` (object — resultUid/status/region/duration/periodStart/output), and, after a relapse, `last_failure` (same shape as `first_result`). `failureResponse` (object) is present only for HTTP checks with `capture_failure_response` enabled that failed AFTER receiving a response: what the probe saw at the incident's current onset — `url`, `statusLine`, `statusCode`, `headers` (sensitive values replaced with `[redacted]`; request headers are never captured), `body` (16 KiB cap, with `truncated` and the original `contentLength`), `contentType`, `bodyBytes`, `bodySha256`, `binary` (true when only metadata was kept), `capturedAt`, `remoteAddr` and `region`. It is overwritten on reopen, and dropped when the new onset has no capture. **This block is operator-only — it is never serialized onto a status page or a subscriber payload.**. |
| `attachments` | array of IncidentAttachment | no | Evidence blobs attached to this incident (spec 2026-08-21-01). Present on the DETAIL endpoint only — the list endpoint never populates it. Today the only kind is `screenshot`: the image a browser check captured when the incident opened or reopened, for checks with the browser `screenshot` option enabled. Captures are WebP (`image/webp`); read the entry's `mimeType` rather than assuming a format. **Operator-only, exactly like `details`.** Each entry carries a short-lived SIGNED download URL, so it is never serialized onto a status page or a subscriber payload. |
| `attachments[].uid` | string (uuid) | yes | The `files` row uid. |
| `attachments[].kind` | string | yes | Attachment kind. `screenshot` is an image of what a failing browser check's page looked like — WebP today, and `mimeType` is the authority (the server sniffs the stored bytes and accepts `image/png`, `image/jpeg` and `image/webp`); `traceroute` is a JSON MTR-style path capture (`nettrace.Capture`: mode, hops with address/PTR/loss and min/avg/max RTT) taken after a network-reachability failure opened the incident. Fetch and parse the JSON from `downloadUrl` — it is never inlined into this payload. One of: `screenshot`, `traceroute`. |
| `attachments[].name` | string | yes |  |
| `attachments[].mimeType` | string | yes | Content type as SNIFFED at write time from the bytes themselves, not as declared by the uploader. |
| `attachments[].size` | integer (int64) | yes |  |
| `attachments[].downloadUrl` | string | yes | RELATIVE, short-lived signed URL (`/pub/files/<uid>?exp=…&sig=…`). Relative so it resolves against whichever host served the dashboard — SolidPing answers on several. Re-signed on every fetch of the incident; do not cache it. |
| `attachments[].createdAt` | string (date-time) | yes |  |
| `attachments[].capturedAt` | string (date-time) | no | When the probe took the capture. For a screenshot this is a moment AFTER failure detection, not the failing frame itself; for a traceroute it is when the sweep STARTED, which is always after the failing result was already reported. |
| `attachments[].region` | string | no | Probing region, stamped server-side from the persisted result row. |
| `attachments[].checkUid` | string (uuid) | no |  |
| `attachments[].trigger` | string | no | What caused the capture to be kept. One of: `incident-open`, `incident-reopen`, `agent-upload`. |
| `targets` | array of IncidentTarget | no | The checks and check groups a declared incident covers. Present on every declared incident, absent on the others. |
| `targets[].uid` | string (uuid) | yes |  |
| `targets[].checkUid` | string (uuid) | no |  |
| `targets[].checkSlug` | string | no |  |
| `targets[].checkName` | string | no |  |
| `targets[].checkGroupUid` | string (uuid) | no |  |
| `targets[].checkGroupSlug` | string | no |  |
| `targets[].checkGroupName` | string | no |  |

### 201

Post-mortem drafted

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string (uuid) | no |  |
| `number` | integer (int64) | no | Short per-organization incident reference, rendered as `#42` in the dashboard, Slack and Telegram. Assigned at creation, never reused. |
| `checkUid` | string (uuid) | no | The incident's check. Absent on a declared incident that names no check (`source: declared`). |
| `checkSlug` | string | no |  |
| `checkName` | string | no |  |
| `source` | string | no | Who opened the incident: `check` (the check pipeline, auto-resolved on recovery) or `declared` (a human, from Slack or the API; only a human resolves it). One of: `check`, `declared`. |
| `severity` | string | no | Declared incidents only. One of: `critical`, `major`, `minor`. |
| `postmortem` | string | no | Markdown post-mortem. Returned by the detail endpoint and the post-mortem endpoints only. |
| `postmortemUpdatedAt` | string (date-time) | no |  |
| `postmortemUpdatedBy` | string (uuid) | no |  |
| `kind` | string | no | What the incident is ABOUT: `check` (an outage), `slo_burn` (an error-budget burn-rate alert) or `degraded` (a check that fails intermittently or answers far slower than usual — the target may well be up right now). One of: `check`, `slo_burn`, `degraded`. |
| `state` | string | no | One of: `active`, `resolved`. |
| `startedAt` | string (date-time) | no |  |
| `resolvedAt` | string (date-time) | no |  |
| `escalatedAt` | string (date-time) | no |  |
| `acknowledgedAt` | string (date-time) | no |  |
| `acknowledgedBy` | string (uuid) | no | UID of the SolidPing user credited with the acknowledgment. **Present only when the acker maps to a platform account** — the dashboard, a magic link whose recipient address matches a user, or a linked Telegram chat. A Slack, Discord or phone acknowledgment leaves this null, because those people have no `users` row. Read `acknowledgedByActor` to render an attribution; this field alone says "nobody" for the majority of real acknowledgments. |
| `acknowledgedByActor` | object | no | Resolved, display-ready identity of the acker: a name to render and the channel it came from. Derived from the `users` row when `acknowledgedBy` is set, and from the `incident.acknowledged` event payload otherwise. **Returned by the DETAIL endpoint and by `POST .../ack` only.** The list endpoint omits it — resolving it costs a user lookup and an event lookup per incident, which a 100-row page cannot afford. |
| `acknowledgedByActor.name` | string | yes | Human label to render — the SolidPing user's name or email, or the chat username / email address / phone number recorded on the event. Never empty; falls back to `Unknown` when nothing is recoverable. |
| `acknowledgedByActor.via` | string | no | Channel the action came from. Absent for actions recorded before the channel was captured. One of: `web`, `slack`, `discord`, `telegram`, `email`, `phone`, `manual`, `auto`. |
| `acknowledgedByActor.userUid` | string (uuid) | no | SolidPing user the action is credited to. Absent for chat and phone actors with no platform account. |
| `failureCount` | integer | no |  |
| `flapLevel` | integer | no | The check's flap count at the moment this incident opened or last reopened — a snapshot, not a live value. 0 (omitted) means it opened at the base level, not escalated by the adaptive-recovery flapping layer. |
| `title` | string | no |  |
| `titleI18n` | LocalizedText | no | Recipe of a sentence the server generated (an incident title, an auto-published status-page entry and its updates): a message key and the values it interpolates, so a client renders the sentence in its reader's language. The literal text next to it stays the fallback for an unknown key. Absent once a person wrote or edited the text. |
| `titleI18n.key` | string | yes | Message key, namespaced by producer: `incident.title.*` (`down`, `downUnnamed`, `degradedFailures`, `degradedFailuresAvailability`, `degradedSlow`, `sloFastBurn`, `sloSlowBurn`) or `publication.*` (status-page templates). Example: `"incident.title.down"`. |
| `titleI18n.params` | object | no | Interpolated values. A `publication.*` recipe without `name` stands for an unnamed component. |
| `titleI18n.params.name` | string | no |  |
| `titleI18n.params.failures` | integer | no |  |
| `titleI18n.params.probes` | integer | no |  |
| `titleI18n.params.slow` | integer | no |  |
| `titleI18n.params.thresholdMs` | integer | no |  |
| `titleI18n.params.availability` | number | no | Percentage, rounded to one decimal. |
| `titleI18n.params.rate` | number | no | SLO burn rate, rounded to one decimal. |
| `description` | string | no |  |
| `check` | IncidentCheck | no | Embedded check details for incidents. |
| `check.slug` | string | no |  |
| `check.type` | string | no |  |
| `check.config` | object | no |  |
| `details` | object | no | Snapshot of the failing result captured at incident open/reopen: `failure_reason` (string), `first_result` (object — resultUid/status/region/duration/periodStart/output), and, after a relapse, `last_failure` (same shape as `first_result`). `failureResponse` (object) is present only for HTTP checks with `capture_failure_response` enabled that failed AFTER receiving a response: what the probe saw at the incident's current onset — `url`, `statusLine`, `statusCode`, `headers` (sensitive values replaced with `[redacted]`; request headers are never captured), `body` (16 KiB cap, with `truncated` and the original `contentLength`), `contentType`, `bodyBytes`, `bodySha256`, `binary` (true when only metadata was kept), `capturedAt`, `remoteAddr` and `region`. It is overwritten on reopen, and dropped when the new onset has no capture. **This block is operator-only — it is never serialized onto a status page or a subscriber payload.**. |
| `attachments` | array of IncidentAttachment | no | Evidence blobs attached to this incident (spec 2026-08-21-01). Present on the DETAIL endpoint only — the list endpoint never populates it. Today the only kind is `screenshot`: the image a browser check captured when the incident opened or reopened, for checks with the browser `screenshot` option enabled. Captures are WebP (`image/webp`); read the entry's `mimeType` rather than assuming a format. **Operator-only, exactly like `details`.** Each entry carries a short-lived SIGNED download URL, so it is never serialized onto a status page or a subscriber payload. |
| `attachments[].uid` | string (uuid) | yes | The `files` row uid. |
| `attachments[].kind` | string | yes | Attachment kind. `screenshot` is an image of what a failing browser check's page looked like — WebP today, and `mimeType` is the authority (the server sniffs the stored bytes and accepts `image/png`, `image/jpeg` and `image/webp`); `traceroute` is a JSON MTR-style path capture (`nettrace.Capture`: mode, hops with address/PTR/loss and min/avg/max RTT) taken after a network-reachability failure opened the incident. Fetch and parse the JSON from `downloadUrl` — it is never inlined into this payload. One of: `screenshot`, `traceroute`. |
| `attachments[].name` | string | yes |  |
| `attachments[].mimeType` | string | yes | Content type as SNIFFED at write time from the bytes themselves, not as declared by the uploader. |
| `attachments[].size` | integer (int64) | yes |  |
| `attachments[].downloadUrl` | string | yes | RELATIVE, short-lived signed URL (`/pub/files/<uid>?exp=…&sig=…`). Relative so it resolves against whichever host served the dashboard — SolidPing answers on several. Re-signed on every fetch of the incident; do not cache it. |
| `attachments[].createdAt` | string (date-time) | yes |  |
| `attachments[].capturedAt` | string (date-time) | no | When the probe took the capture. For a screenshot this is a moment AFTER failure detection, not the failing frame itself; for a traceroute it is when the sweep STARTED, which is always after the failing result was already reported. |
| `attachments[].region` | string | no | Probing region, stamped server-side from the persisted result row. |
| `attachments[].checkUid` | string (uuid) | no |  |
| `attachments[].trigger` | string | no | What caused the capture to be kept. One of: `incident-open`, `incident-reopen`, `agent-upload`. |
| `targets` | array of IncidentTarget | no | The checks and check groups a declared incident covers. Present on every declared incident, absent on the others. |
| `targets[].uid` | string (uuid) | yes |  |
| `targets[].checkUid` | string (uuid) | no |  |
| `targets[].checkSlug` | string | no |  |
| `targets[].checkName` | string | no |  |
| `targets[].checkGroupUid` | string (uuid) | no |  |
| `targets[].checkGroupSlug` | string | no |  |
| `targets[].checkGroupName` | string | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 409

The incident is not resolved yet.

Body: an `Error` object (`title`, `code`, `detail`).
