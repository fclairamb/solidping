# List a check's latest screenshots

`GET /api/v1/orgs/{org}/checks/{checkUid}/screenshots`

The check's latest page captures, newest first: the screenshots its incidents carry, the captures of failing runs that opened no incident (a validating run, a blip, a regional failure, a run of an outage whose incident already holds its onset capture), and "Capture now" captures. A check keeps at most 5 captures of its own (the oldest is retired on the sixth); incident captures live as long as their incident. Any check type answers — a type that never captures returns an empty list. Next to `data`, `captureOutcome` reports the latest "Capture now" request that produced no screenshot, and why (browser and js checks only). Captures are viewport-only, 1280x800. Operator-only: never exposed on a status page, badge or subscriber payload. Same authorization as reading the check.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `checkUid` | path | string | yes | Check UID (UUID) or slug |
| `limit` | query | integer | no | How many captures to return (values above 20 are clamped). Default: `5`. |

## Responses

### 200

The check's latest screenshots

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of CheckScreenshot | yes |  |
| `data[].uid` | string (uuid) | yes | The `files` row uid. |
| `data[].mimeType` | string | yes | Content type as sniffed at write time (`image/webp` today). |
| `data[].size` | integer (int64) | yes |  |
| `data[].downloadUrl` | string | yes | RELATIVE, short-lived (1 h) signed URL (`/pub/files/<uid>?exp=…&sig=…`), the same one an incident's attachment carries. Re-signed on every fetch; do not cache it. |
| `data[].capturedAt` | string (date-time) | yes | When the probe took the capture — for a failing run, a moment AFTER failure detection. A private agent's upload carries no capture time, so this is then when the server stored it. |
| `data[].region` | string | no | Probing region, stamped server-side. |
| `data[].trigger` | string | no | Why the capture was kept: it opened (`incident-open`) or reopened (`incident-reopen`) an incident, it is a failing run that opened none (`check-failure`), it was requested (`capture-now`), or it was uploaded by a private agent (`agent-upload`). One of: `incident-open`, `incident-reopen`, `check-failure`, `capture-now`, `agent-upload`. |
| `data[].incidentUid` | string (uuid) | no | The incident the capture is attached to. Absent for a check-scoped capture. |
| `captureOutcome` | CheckCaptureOutcome | no | The check's latest FAILED "Capture now" request: a run carried the request and came back without a screenshot (the capture errored or timed out, was over the size limit, the browser was unreachable, or a js script never called `page.screenshot()`). Absent when no request failed. A successful capture has no outcome here: its image in `data` is the answer. Match `requestedAt` against the `requestedAt` returned by `POST …/screenshots/capture` to tell whether the request being waited on failed. |
| `captureOutcome.requestedAt` | string (date-time) | yes | The request this outcome answers, as the capture endpoint returned it. |
| `captureOutcome.failed` | boolean | yes | Always true today. |
| `captureOutcome.error` | string | no | Why the run produced no screenshot. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 422

Validation error

Body: an `Error` object (`title`, `code`, `detail`).
