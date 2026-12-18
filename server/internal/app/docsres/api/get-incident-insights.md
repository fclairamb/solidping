# Incident insights

`GET /api/v1/orgs/{org}/incidents/insights`

Aggregates the check outages active during a trailing period (started before its end, still open or resolved inside it; downtime is clipped to the period): the checks that fail the most, the time to acknowledge, the time to resolve and how incidents were resolved. Medians and nearest-rank p90, never means. Rolled-up (paging-suppressed) incidents count in the checks table and the resolve time but not in the acknowledge sample or rate. SLO burn and degraded incidents are not counted. At most 5000 incidents are read, then `truncated` is true.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `period` | query | string | no | Trailing window, one of 7d, 30d (default), 90d. Anything else is a 400 VALIDATION_ERROR. One of: `7d`, `30d`, `90d`. Default: `"30d"`. |

## Responses

### 200

Incident insights

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `period` | string | yes |  |
| `windowStart` | string (date-time) | yes |  |
| `windowEnd` | string (date-time) | yes |  |
| `truncated` | boolean | yes |  |
| `summary` | object | yes |  |
| `summary.incidentCount` | integer | no |  |
| `summary.pagedCount` | integer | no | Incidents that were not rolled up, the base of ackRate. |
| `summary.acknowledgedCount` | integer | no |  |
| `summary.ackRate` | number | no | 0 to 1. |
| `summary.timeToAcknowledge` | IncidentInsightsDuration | no |  |
| `summary.timeToAcknowledge.medianSeconds` | integer (int64), nullable | no |  |
| `summary.timeToAcknowledge.p90Seconds` | integer (int64), nullable | no |  |
| `summary.timeToAcknowledge.sampleCount` | integer | no |  |
| `summary.timeToResolve` | IncidentInsightsDuration | no |  |
| `summary.timeToResolve.medianSeconds` | integer (int64), nullable | no |  |
| `summary.timeToResolve.p90Seconds` | integer (int64), nullable | no |  |
| `summary.timeToResolve.sampleCount` | integer | no |  |
| `summary.byResolution` | object | no |  |
| `summary.byResolution.auto` | IncidentInsightsResolution | no |  |
| `summary.byResolution.auto.count` | integer | no |  |
| `summary.byResolution.auto.medianSeconds` | integer (int64), nullable | no |  |
| `summary.byResolution.auto.p90Seconds` | integer (int64), nullable | no |  |
| `summary.byResolution.manual` | IncidentInsightsResolution | no |  |
| `summary.byResolution.manual.count` | integer | no |  |
| `summary.byResolution.manual.medianSeconds` | integer (int64), nullable | no |  |
| `summary.byResolution.manual.p90Seconds` | integer (int64), nullable | no |  |
| `summary.byResolution.other` | IncidentInsightsResolution | no |  |
| `summary.byResolution.other.count` | integer | no |  |
| `summary.byResolution.other.medianSeconds` | integer (int64), nullable | no |  |
| `summary.byResolution.other.p90Seconds` | integer (int64), nullable | no |  |
| `checks` | array of object | yes | Top 20 checks by incident count, ties broken by downtime. |
| `checks[].checkUid` | string | no |  |
| `checks[].checkName` | string | no |  |
| `checks[].checkSlug` | string | no |  |
| `checks[].incidentCount` | integer | no |  |
| `checks[].downtimeSeconds` | integer (int64) | no |  |
| `checks[].relapseCount` | integer | no |  |
| `checks[].lastIncidentAt` | string (date-time), nullable | no |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).
