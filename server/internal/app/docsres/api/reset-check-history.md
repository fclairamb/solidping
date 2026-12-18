# Reset the history of a check before a date

`DELETE /api/v1/orgs/{org}/checks/{checkUid}/results`

Deletes the history of the check before `before`: its results, raw and aggregated, the archive files of the deleted hours and days (when the result archive is on), and its incidents resolved before the date with their status page publications. An incident still open, or resolved after the date, stays. The current status of the check is not touched. Results are rolled up into hourly, daily and monthly buckets, and a bucket cannot be split: when `before` falls inside one, the whole bucket is deleted and `effectiveBefore` is its end. A date in the future means now: a full wipe is the call with the date set to now. SLOs, badges and status pages read the same results, so they follow; public pages catch up when their HTTP cache expires. A `check.history_reset` event records the user and the dates in the audit log. Org admins only.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `checkUid` | path | string | yes | Check UID (UUID) or slug |
| `before` | query | string (date-time) | yes | RFC 3339 date; the history before it is deleted. |
| `dryRun` | query | boolean | no | `true` deletes nothing and returns the effective date and the counts a reset would have now (the dashboard shows them in its confirmation). |

## Responses

### 200

History reset (or, with dryRun, what a reset would delete)

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `checkUid` | string (uuid) | yes |  |
| `before` | string (date-time) | yes | The requested date (now when a future date was asked). |
| `effectiveBefore` | string (date-time) | yes | The date the history is reset before: the end of the aggregated bucket `before` falls in, else `before`. |
| `deletedResults` | integer (int64) | yes | Result rows deleted, raw and aggregated. |
| `deletedIncidents` | integer | yes | Resolved incidents deleted. |
| `deletedPublications` | integer | yes | Status page publications withdrawn with them. |
| `dryRun` | boolean | yes | True when nothing was deleted. |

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
