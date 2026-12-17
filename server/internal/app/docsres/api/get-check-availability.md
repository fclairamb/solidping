# Per-period availability statistics for a single check

`GET /api/v1/orgs/{org}/checks/{check}/availability`

Returns real, server-measured availability for each requested period (replacing the old client-side estimate). availabilityPct and downtimeSeconds are probe-ratio (the share of probes that succeeded); the incidents block reports confirmed-outage wall-clock time. A period with no data has availabilityPct=null and hasData=false (no data is not 100%).

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `check` | path | string | yes | Check UID (UUID) or slug |
| `periods` | query | string | yes | Comma-separated period tokens. Each is a trailing duration (suffixes h/d/w/y, e.g. 24h, 7d, 30d, 90d, 365d, 1y) or a calendar token (today, mtd, ytd) resolved against tz. Unknown tokens are rejected (VALIDATION_ERROR); at most 12 periods, none exceeding the day-tier retention horizon (~12 months). |
| `tz` | query | string | no | IANA time zone used to resolve the calendar tokens (today/mtd/ytd). Trailing durations are tz-independent. Defaults to UTC. Default: `"UTC"`. |

## Responses

### 200

Per-period availability statistics

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of AvailabilityPeriod | no |  |
| `data[].period` | string | no | The requested period token, echoed back. Example: `"7d"`. |
| `data[].windowStart` | string (date-time) | no | Start of the resolved window (inclusive). |
| `data[].windowEnd` | string (date-time) | no | End of the resolved window (exclusive) — always "now". |
| `data[].monitoredSeconds` | integer (int64) | no | min(windowLength, now − check.createdAt). Time before the check existed is not measured (and not downtime). |
| `data[].partial` | boolean | no | True when the check is younger than the window, so it was monitored for only part of it. |
| `data[].hasData` | boolean | no | False when the window has no countable probes (then availabilityPct is null). |
| `data[].totalChecks` | integer | no | Total countable probes in the window. |
| `data[].successfulChecks` | integer | no | Probes counted as up (up + warning). |
| `data[].availabilityPct` | number, nullable | no | Probe-ratio availability (successfulChecks / totalChecks × 100). Null when totalChecks == 0 — no data is not 100%. |
| `data[].coverage` | number, nullable | no | Share of the monitored time that some region measured, in [0, 1]. Each aggregate bucket (an hour, or a day or month for old data) counts as measured in proportion to min(results, ceil(bucket length / period)), with no region multiplier: a period is measured as soon as any region reported, so a change of the check's regions never rewrites the past. An 8-hour gap in a 24-hour window reads 0.67. Null only when nothing was expected. |
| `data[].unmeasuredSeconds` | integer (int64) | no | The part of monitoredSeconds nobody measured: (1 − coverage) × monitoredSeconds. Neither uptime nor downtime. |
| `data[].downtimeSeconds` | integer (int64) | no | Probe-time downtime over MEASURED time only: (1 − availabilityPct/100) × monitoredSeconds × coverage. |
| `data[].incidents` | PeriodIncidents | no | Confirmed-outage (wall-clock) stats for the window, built from incidents whose started_at falls inside it, clamped to the window edges (an unresolved incident runs to now). |
| `data[].incidents.count` | integer | no | Number of incidents that started in the window. |
| `data[].incidents.longestSeconds` | integer (int64) | no | Longest single incident, clamped to the window. |
| `data[].incidents.averageSeconds` | integer (int64) | no | Average incident duration. |
| `data[].incidents.totalDowntimeSeconds` | integer (int64) | no | Sum of clamped incident durations. |

### 400

Invalid period or timezone parameter

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
