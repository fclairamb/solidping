# Export every kind as one manifest

`GET /api/v1/orgs/{org}/export`

The v2 export document with `checks`, `channels`, `maintenanceWindows` and `statusPages`, a starting point for `sp apply`. Channel secrets are never exported (`secrets: stripped`). Admin only.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Responses

### 200

The manifest

Content type: `application/json`

Type: `object`

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
