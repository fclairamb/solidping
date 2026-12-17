# Error-budget burn-down for the current window

`GET /api/v1/orgs/{org}/slos/{uid}/burndown`

Cumulative series. Consumption is accrued per step and summed forward, so `budgetRemainingSeconds` is monotonically non-increasing by construction — it cannot climb back up when probe density changes. It is not clamped at zero: an overspent budget reports a negative remainder. A step with no countable probe spends nothing (no data is not downtime).

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string | yes | SLO UID or slug |

## Responses

### 200

Burn-down series

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `window` | SLOWindow | no |  |
| `window.start` | string (date-time) | no |  |
| `window.end` | string (date-time) | no |  |
| `window.label` | string | no |  |
| `targetPct` | number (double) | no |  |
| `budgetTotalSeconds` | integer (int64) | no | The window's whole allowance, evaluated once. Every point's `budgetRemainingSeconds` is this value minus the consumption accrued up to it, and every point's `idealRemainingSeconds` is this value decayed linearly. |
| `data` | array of SLOBurndownPoint | no |  |
| `data[].at` | string (date-time) | no | End of the step, exclusive, in UTC. |
| `data[].budgetRemainingSeconds` | integer (int64) | no | Negative once the budget is overspent. |
| `data[].idealRemainingSeconds` | integer (int64) | no | The pace that spends the budget exactly over the window, drawn against the response-level `budgetTotalSeconds` so the two series stay comparable. |
| `data[].attainmentPct` | number (double), nullable | no |  |
| `data[].hasData` | boolean | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
