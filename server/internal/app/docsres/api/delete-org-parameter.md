# Delete an organization parameter

`DELETE /api/v1/orgs/{org}/parameters/{key}`

Removes the parameter. Every check whose config references it will fail with `unresolved secret reference` at its next execution, so a missing key answers 404 rather than a silent success. Admin only.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `key` | path | string | yes | Parameter key |

## Responses

### 204

Parameter deleted

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
