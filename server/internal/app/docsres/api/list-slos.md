# List service-level objectives

`GET /api/v1/orgs/{org}/slos`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `checkUid` | query | string | no | Restrict to objectives scoped directly to this check |
| `limit` | query | integer | no | Maximum results (1-200) |

## Responses

### 200

List of objectives

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of SLO | no |  |
| `data[].uid` | string | no |  |
| `data[].name` | string | no |  |
| `data[].slug` | string | no |  |
| `data[].checkUid` | string | no | Set when the objective is scoped to one check. |
| `data[].checkGroupUid` | string | no | Set when the objective is scoped to one check group. |
| `data[].checkName` | string | no |  |
| `data[].checkGroupName` | string | no |  |
| `data[].targetPct` | number (double) | no |  |
| `data[].timezone` | string | no | IANA zone the calendar month is resolved in. |
| `data[].excludeMaintenance` | boolean | no |  |
| `data[].enabled` | boolean | no |  |
| `data[].burning` | boolean | no | True while at least one burn-rate alert policy on this objective has an open incident. Derived from the incident rows, never stored. |
| `data[].createdAt` | string (date-time) | no |  |
| `data[].updatedAt` | string (date-time) | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
