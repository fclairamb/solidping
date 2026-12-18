# Past monthly windows for an objective

`GET /api/v1/orgs/{org}/slos/{uid}/history`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string | yes | SLO UID or slug |
| `months` | query | integer | no | How many calendar months to return (default 12). Bounded at 36: the value drives an allocation of one window per month, so anything above the ceiling is rejected with 400 rather than clamped. |

## Responses

### 200

Monthly history, most recent first

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of SLOStatusRow | no |  |
| `data[].window` | SLOWindow | no |  |
| `data[].window.start` | string (date-time) | no |  |
| `data[].window.end` | string (date-time) | no |  |
| `data[].window.label` | string | no |  |
| `data[].attainmentPct` | number (double), nullable | no | null when the window carries no countable probe. No data is NOT 100% — the same rule the availability API follows. |
| `data[].hasData` | boolean | no |  |
| `data[].targetPct` | number (double) | no |  |
| `data[].totalChecks` | integer | no |  |
| `data[].successfulChecks` | integer | no |  |
| `data[].monitoredSeconds` | integer (int64) | no | The whole window's monitorable duration; the budget basis. |
| `data[].elapsedSeconds` | integer (int64) | no | The part of monitoredSeconds already elapsed; the consumption basis. |
| `data[].budgetTotalSeconds` | integer (int64) | no |  |
| `data[].budgetConsumedSeconds` | integer (int64) | no | Spent over MEASURED time only: failure ratio × elapsedSeconds × dataCoverage (when known). |
| `data[].budgetRemainingSeconds` | integer (int64) | no | Negative when the budget is overspent. |
| `data[].excludedMaintenanceSeconds` | integer (int64) | no |  |
| `data[].dataCoverage` | number (double), nullable | no | Share of the elapsed window some region measured, per check and per aggregate bucket with no region multiplier (as the availability endpoint's coverage), summed over the scope's checks. A low value means the attainment describes only part of the window. |
| `data[].burnRate` | number (double), nullable | no | Observed error rate divided by allowed error rate. |
| `data[].projectedExhaustionAt` | string (date-time), nullable | no |  |
| `data[].state` | string | no | One of: `healthy`, `at_risk`, `breached`, `unknown`. |
| `data[].partial` | boolean | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
