# Delete a section

`DELETE /api/v1/orgs/{org}/status-pages/{statusPageUid}/sections/{sectionUid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `statusPageUid` | path | string | yes | Status page UID or slug |
| `sectionUid` | path | string | yes | Section UID or slug |

## Responses

### 204

Section deleted

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
