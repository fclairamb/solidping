# Remove a subscriber from a status page

`DELETE /api/v1/orgs/{org}/status-pages/{statusPageUid}/subscribers/{uid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `statusPageUid` | path | string | yes | Status page UID or slug |
| `uid` | path | string (uuid) | yes | Subscriber UID |

## Responses

### 204

Subscriber removed

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
