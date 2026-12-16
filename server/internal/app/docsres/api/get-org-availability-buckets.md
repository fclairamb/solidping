# Bucketed availability for several checks of an org in one call

`GET /api/v1/orgs/{org}/availability/buckets`

Same engine and cell semantics as /api/v1/orgs/{org}/checks/{check}/availability/buckets, for a list of checks at once (the dashboard's "Checks at a glance" 24h strips). Reads raw, hour and day tiers, so a trailing window is filled even though its probes have not been rolled up yet. UIDs that do not belong to the organization are ignored.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `from` | query | string (date-time) | yes | Window start (inclusive), RFC3339. |
| `to` | query | string (date-time) | yes | Window end (exclusive), RFC3339. Must be after `from`. |
| `bucket` | query | string | no | Cell width, in seconds (e.g. 3600) or as a Go duration (e.g. 1h). A whole positive multiple of one hour; at most 200 cells. |
| `checks` | query | string | yes | Comma-separated check UIDs, at most 100. |

## Responses

### 200

Bucketed availability keyed by check UID

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | map of object | yes |  |
| `bucketSeconds` | integer | yes |  |
| `windowStart` | string (date-time) | yes |  |
| `windowEnd` | string (date-time) | yes |  |

### 400

Invalid window or bucket, or more than 100 checks

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
