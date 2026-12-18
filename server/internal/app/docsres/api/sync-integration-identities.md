# Re-run the member identity auto-match

`POST /api/v1/orgs/{org}/integrations/{uid}/identities/sync`

Looks every organization member up in the connected Slack workspace by email (`users.lookupByEmail`) and records the matches. Manual overrides are never overwritten, and a workspace account that two members both resolve to is reported ambiguous and written nowhere. Admin only.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | Channel (connection) UID |

## Responses

### 200

Post-sync state and bucket counts

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of IntegrationIdentity | yes |  |
| `data[].userUid` | string (uuid) | yes |  |
| `data[].email` | string | yes |  |
| `data[].name` | string | no |  |
| `data[].status` | string | yes | matched = the member has an identity on this integration; notFound = their email resolved to nobody in the workspace; ambiguous = the match collided with another member and was deliberately not written. One of: `matched`, `notFound`, `ambiguous`. |
| `data[].externalId` | string | no | Provider-side identifier (Slack user id) rendered as <@id>. |
| `data[].displayName` | string | no |  |
| `data[].source` | string | no | auto = email auto-match; manual = an admin picked it. A re-sync never overwrites manual. One of: `auto`, `manual`. |
| `matchedCount` | integer | yes |  |
| `notFoundCount` | integer | yes |  |
| `ambiguousCount` | integer | yes |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 409

The integration has no connected workspace
