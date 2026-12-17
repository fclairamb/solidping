# List an objective's burn-rate alert policies

`GET /api/v1/orgs/{org}/slos/{uid}/alert-policies`

Two built-in multiwindow burn-rate policies (`fast` and `slow`), materialized on demand so an objective created before the feature existed answers exactly like a new one. Both start disabled — alerting is opt-in. `longBurnRate` / `shortBurnRate` are recomputed for the request rather than read back from the stored readout, and are null (never 0) when a window carries no countable probe.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string | yes | SLO UID or slug |

## Responses

### 200

Alert policies

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of SLOAlertPolicy | no |  |
| `data[].uid` | string (uuid) | no |  |
| `data[].sloUid` | string (uuid) | no |  |
| `data[].kind` | string | no | Built-in identity. Not writable. One of: `fast`, `slow`. |
| `data[].enabled` | boolean | no |  |
| `data[].longWindowSeconds` | integer | no | Significance window. Stored, never derived. |
| `data[].shortWindowSeconds` | integer | no | Confirmation window. Must be <= longWindowSeconds. |
| `data[].threshold` | number (double) | no | Burn-rate multiple both windows must exceed. 1.0 spends the calendar budget exactly by period end. |
| `data[].severity` | string | no | One of: `critical`, `warning`. |
| `data[].minSamples` | integer | no | Per-window probe floor. Below it the window is inconclusive: it does not fire, and it does not count as below-threshold for auto-resolve. |
| `data[].lastEvaluatedAt` | string (date-time), nullable | no |  |
| `data[].longBurnRate` | number (double), nullable | no | Null when the window carries no countable probe. Never 0. |
| `data[].shortBurnRate` | number (double), nullable | no |  |
| `data[].longSamples` | integer | no |  |
| `data[].shortSamples` | integer | no |  |
| `data[].longConclusive` | boolean | no |  |
| `data[].shortConclusive` | boolean | no |  |
| `data[].overThresholdNow` | boolean | no | Both windows are conclusively over the threshold right now. |
| `data[].firing` | boolean | no | An open burn incident exists for this policy. |
| `data[].incidentUid` | string (uuid), nullable | no |  |
| `data[].incidentNumber` | integer (int64), nullable | no |  |
| `data[].firingSince` | string (date-time), nullable | no |  |
| `data[].resolvingSince` | string (date-time), nullable | no | Hysteresis anchor: both windows have been below threshold since this instant, and the incident auto-resolves once that has held for a full short window. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
