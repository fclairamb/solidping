# Tune a burn-rate alert policy

`PATCH /api/v1/orgs/{org}/slos/{uid}/alert-policies/{policyUid}`

`kind` is not writable — there are exactly two built-ins. Changing a threshold or either window clears the auto-resolve hysteresis anchor, which was measured against the old numbers.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string | yes | SLO UID or slug |
| `policyUid` | path | string (uuid) | yes | Burn-rate alert policy UID |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `enabled` | boolean | no |  |
| `longWindowSeconds` | integer | no |  |
| `shortWindowSeconds` | integer | no |  |
| `threshold` | number (double) | no |  |
| `severity` | string | no | One of: `critical`, `warning`. |
| `minSamples` | integer | no |  |

## Responses

### 200

Updated alert policy

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string (uuid) | no |  |
| `sloUid` | string (uuid) | no |  |
| `kind` | string | no | Built-in identity. Not writable. One of: `fast`, `slow`. |
| `enabled` | boolean | no |  |
| `longWindowSeconds` | integer | no | Significance window. Stored, never derived. |
| `shortWindowSeconds` | integer | no | Confirmation window. Must be <= longWindowSeconds. |
| `threshold` | number (double) | no | Burn-rate multiple both windows must exceed. 1.0 spends the calendar budget exactly by period end. |
| `severity` | string | no | One of: `critical`, `warning`. |
| `minSamples` | integer | no | Per-window probe floor. Below it the window is inconclusive: it does not fire, and it does not count as below-threshold for auto-resolve. |
| `lastEvaluatedAt` | string (date-time), nullable | no |  |
| `longBurnRate` | number (double), nullable | no | Null when the window carries no countable probe. Never 0. |
| `shortBurnRate` | number (double), nullable | no |  |
| `longSamples` | integer | no |  |
| `shortSamples` | integer | no |  |
| `longConclusive` | boolean | no |  |
| `shortConclusive` | boolean | no |  |
| `overThresholdNow` | boolean | no | Both windows are conclusively over the threshold right now. |
| `firing` | boolean | no | An open burn incident exists for this policy. |
| `incidentUid` | string (uuid), nullable | no |  |
| `incidentNumber` | integer (int64), nullable | no |  |
| `firingSince` | string (date-time), nullable | no |  |
| `resolvingSince` | string (date-time), nullable | no | Hysteresis anchor: both windows have been below threshold since this instant, and the incident auto-resolves once that has held for a full short window. |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
