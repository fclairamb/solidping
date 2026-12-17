# Delete a severity

`DELETE /api/v1/orgs/{org}/severities/{uid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string | yes | Severity UID or slug |

## Responses

### 204

Severity deleted

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 409

Severity is the default and cannot be deleted

Body: an `Error` object (`title`, `code`, `detail`).
