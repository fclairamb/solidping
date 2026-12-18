# Revoke a status page's kiosk token

`DELETE /api/v1/orgs/{org}/status-pages/{statusPageUid}/kiosk-token`

Clears the stored hash. Any screen still presenting the old token falls straight back to the page's ordinary visibility rules — 401 for a `password` page, 404 for a `private` one — with no distinguishable "revoked" answer. Idempotent: revoking a page that has no token succeeds.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `statusPageUid` | path | string | yes | Status page UID or slug |

## Responses

### 204

Token revoked (or there was none)

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
