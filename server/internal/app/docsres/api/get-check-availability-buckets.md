# Bucketed availability over an arbitrary window for a single check

`GET /api/v1/orgs/{org}/checks/{check}/availability/buckets`

Cuts [from, to) into uniform, hour-aligned availability cells — the data behind the check-detail chart's availability strip. Deliberately a separate route from /api/v1/orgs/{org}/checks/{check}/availability, which speaks trailing calendar tokens with a tz, has no from/to at all and is capped at 12 periods.

Counting is the shared engine's: lifecycle markers and abandoned attempts are excluded from BOTH numerator and denominator, warning counts as up, and maintenance probes count exactly like any other (maintenance exclusion is SLO-only). A cell with no countable probes has hasData=false, availabilityPct=null and status="noData" — no data is not 100%.

Cells are aligned OUTWARD to bucket boundaries, so the series may start before `from` and end after `to`. The `window` object is the exact [from, to) fold (it also includes the month tier, which is deliberately never attributed to a single cell) and is what a client renders when the window is too short for a legible strip.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `check` | path | string | yes | Check UID (UUID) or slug |
| `from` | query | string (date-time) | yes | Window start (inclusive), RFC3339. |
| `to` | query | string (date-time) | yes | Window end (exclusive), RFC3339. Must be after `from`. |
| `bucket` | query | string | no | Cell width as a Go duration. Must be a whole positive multiple of one hour — below an hour a percentage is noise (a 5-minute slice of a 1-minute check quantizes to 0/20/40/…%). At most 200 cells per request. When omitted the server picks the smallest hour-multiple keeping the cell count at or below 60. |
| `region` | query | string | no | Scope the read to one probe region. Omitted sums up/total across every region rather than averaging their percentages. |

## Responses

### 200

Bucketed availability

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of AvailabilityBucket | yes | The cell series, oldest first, aligned to bucketSeconds boundaries. |
| `data[].periodStart` | string (date-time) | yes | Start of the cell (inclusive). |
| `data[].periodEnd` | string (date-time) | yes | End of the cell (exclusive). |
| `data[].hasData` | boolean | yes | False when the cell has no countable probes (then availabilityPct is null). |
| `data[].availabilityPct` | number, nullable | yes | successfulChecks / totalChecks × 100. Null when totalChecks == 0 — no data is not 100%. |
| `data[].totalChecks` | integer | yes | Countable probes in the cell. |
| `data[].successfulChecks` | integer | yes | Probes counted as up (up + warning). |
| `data[].status` | string | yes | The shared availability colour vocabulary — the same classifier the public status page and the badge uptime bar use, including the small-bucket guard (a cell with exactly one failed sample is never "down"). `maintenance` is a cell measured only during an active maintenance window, or that failed only during it, while the organization excludes maintenance (`availabilityExcludeMaintenance`). One of: `up`, `degraded`, `down`, `noData`, `maintenance`. |
| `data[].avgDurationMs` | number | no | Mean response time of the cell's probes; omitted when none carried one. |
| `data[].maintenanceChecks` | integer | no | Probes of the cell recorded during an active maintenance window. Omitted when zero or when the organization does not exclude maintenance; then totalChecks / successfulChecks / availabilityPct already leave them out. |
| `data[].maintenanceFailures` | integer | no | How many of `maintenanceChecks` failed. Omitted when zero. |
| `window` | object | yes | The whole-window fold over exactly [from, to) — NOT the sum of the cells, which are aligned outward and can span more time than was requested. |
| `window.periodStart` | string (date-time) | yes | Start of the cell (inclusive). |
| `window.periodEnd` | string (date-time) | yes | End of the cell (exclusive). |
| `window.hasData` | boolean | yes | False when the cell has no countable probes (then availabilityPct is null). |
| `window.availabilityPct` | number, nullable | yes | successfulChecks / totalChecks × 100. Null when totalChecks == 0 — no data is not 100%. |
| `window.totalChecks` | integer | yes | Countable probes in the cell. |
| `window.successfulChecks` | integer | yes | Probes counted as up (up + warning). |
| `window.status` | string | yes | The shared availability colour vocabulary — the same classifier the public status page and the badge uptime bar use, including the small-bucket guard (a cell with exactly one failed sample is never "down"). `maintenance` is a cell measured only during an active maintenance window, or that failed only during it, while the organization excludes maintenance (`availabilityExcludeMaintenance`). One of: `up`, `degraded`, `down`, `noData`, `maintenance`. |
| `window.avgDurationMs` | number | no | Mean response time of the cell's probes; omitted when none carried one. |
| `window.maintenanceChecks` | integer | no | Probes of the cell recorded during an active maintenance window. Omitted when zero or when the organization does not exclude maintenance; then totalChecks / successfulChecks / availabilityPct already leave them out. |
| `window.maintenanceFailures` | integer | no | How many of `maintenanceChecks` failed. Omitted when zero. |
| `bucketSeconds` | integer | yes | The resolved cell width in seconds (always a multiple of 3600). Example: `21600`. |
| `windowStart` | string (date-time) | yes | The requested window start, echoed back. |
| `windowEnd` | string (date-time) | yes | The requested window end, echoed back. |
| `region` | string | no | The region filter, omitted when the read summed every region. |

### 400

Invalid window or bucket parameter

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
