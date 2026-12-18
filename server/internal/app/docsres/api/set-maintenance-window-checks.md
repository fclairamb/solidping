# Set the checks covered by a maintenance window

`PUT /api/v1/orgs/{org}/maintenance-windows/{uid}/checks`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | Maintenance window UID |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `checkUids` | array of string (uuid) | no |  |
| `checkGroupUids` | array of string (uuid) | no |  |

## Responses

### 204

Check associations updated

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
