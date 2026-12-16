# Evaluate an objective over the current calendar window

`GET /api/v1/orgs/{org}/slos/{uid}/status`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string | yes | SLO UID or slug |

## Responses

### 200

Current window status

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `slo` | SLO | no |  |
| `slo.uid` | string | no |  |
| `slo.name` | string | no |  |
| `slo.slug` | string | no |  |
| `slo.checkUid` | string | no | Set when the objective is scoped to one check. |
| `slo.checkGroupUid` | string | no | Set when the objective is scoped to one check group. |
| `slo.checkName` | string | no |  |
| `slo.checkGroupName` | string | no |  |
| `slo.targetPct` | number (double) | no |  |
| `slo.timezone` | string | no | IANA zone the calendar month is resolved in. |
| `slo.excludeMaintenance` | boolean | no |  |
| `slo.enabled` | boolean | no |  |
| `slo.burning` | boolean | no | True while at least one burn-rate alert policy on this objective has an open incident. Derived from the incident rows, never stored. |
| `slo.createdAt` | string (date-time) | no |  |
| `slo.updatedAt` | string (date-time) | no |  |
| `current` | SLOStatusRow | no |  |
| `current.window` | SLOWindow | no |  |
| `current.window.start` | string (date-time) | no |  |
| `current.window.end` | string (date-time) | no |  |
| `current.window.label` | string | no |  |
| `current.attainmentPct` | number (double), nullable | no | null when the window carries no countable probe. No data is NOT 100% — the same rule the availability API follows. |
| `current.hasData` | boolean | no |  |
| `current.targetPct` | number (double) | no |  |
| `current.totalChecks` | integer | no |  |
| `current.successfulChecks` | integer | no |  |
| `current.monitoredSeconds` | integer (int64) | no | The whole window's monitorable duration; the budget basis. |
| `current.elapsedSeconds` | integer (int64) | no | The part of monitoredSeconds already elapsed; the consumption basis. |
| `current.budgetTotalSeconds` | integer (int64) | no |  |
| `current.budgetConsumedSeconds` | integer (int64) | no | Spent over MEASURED time only: failure ratio × elapsedSeconds × dataCoverage (when known). |
| `current.budgetRemainingSeconds` | integer (int64) | no | Negative when the budget is overspent. |
| `current.excludedMaintenanceSeconds` | integer (int64) | no |  |
| `current.dataCoverage` | number (double), nullable | no | Share of the elapsed window some region measured, per check and per aggregate bucket with no region multiplier (as the availability endpoint's coverage), summed over the scope's checks. A low value means the attainment describes only part of the window. |
| `current.burnRate` | number (double), nullable | no | Observed error rate divided by allowed error rate. |
| `current.projectedExhaustionAt` | string (date-time), nullable | no |  |
| `current.state` | string | no | One of: `healthy`, `at_risk`, `breached`, `unknown`. |
| `current.partial` | boolean | no |  |
| `incidents` | object | no |  |
| `incidents.count` | integer | no |  |
| `incidents.longestSeconds` | integer (int64) | no |  |
| `incidents.averageSeconds` | integer (int64) | no |  |
| `incidents.totalDowntimeSeconds` | integer (int64) | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
