# Get a service-level objective

`GET /api/v1/orgs/{org}/slos/{uid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string | yes | SLO UID or slug |

## Responses

### 200

Objective

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string | no |  |
| `name` | string | no |  |
| `slug` | string | no |  |
| `checkUid` | string | no | Set when the objective is scoped to one check. |
| `checkGroupUid` | string | no | Set when the objective is scoped to one check group. |
| `checkName` | string | no |  |
| `checkGroupName` | string | no |  |
| `targetPct` | number (double) | no |  |
| `timezone` | string | no | IANA zone the calendar month is resolved in. |
| `excludeMaintenance` | boolean | no |  |
| `enabled` | boolean | no |  |
| `burning` | boolean | no | True while at least one burn-rate alert policy on this objective has an open incident. Derived from the incident rows, never stored. |
| `createdAt` | string (date-time) | no |  |
| `updatedAt` | string (date-time) | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
