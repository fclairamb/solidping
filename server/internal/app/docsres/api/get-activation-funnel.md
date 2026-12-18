# Organization activation funnel

`GET /api/v1/system/activation`

Returns one row per organization with the timestamps for each activation milestone (signup, first check, first result, first notification, first incident). Super-admin only.

## Authentication

`Authorization: Bearer <token>`.

## Responses

### 200

Activation funnel rows

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of ActivationFunnelRow | yes |  |
| `data[].organizationUid` | string | yes |  |
| `data[].slug` | string | yes |  |
| `data[].name` | string | yes |  |
| `data[].signupAt` | string (date-time) | no |  |
| `data[].firstCheckAt` | string (date-time) | no |  |
| `data[].firstResultAt` | string (date-time) | no |  |
| `data[].firstNotifierAt` | string (date-time) | no |  |
| `data[].firstIncidentAt` | string (date-time) | no |  |
| `data[].orgCreatedAt` | string (date-time) | yes |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).
