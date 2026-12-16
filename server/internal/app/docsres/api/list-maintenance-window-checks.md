# List the checks covered by a maintenance window

`GET /api/v1/orgs/{org}/maintenance-windows/{uid}/checks`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | Maintenance window UID |

## Responses

### 200

List of check associations

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of MaintenanceWindowCheck | no |  |
| `data[].uid` | string (uuid) | yes |  |
| `data[].checkUid` | string (uuid) | no |  |
| `data[].checkGroupUid` | string (uuid) | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
