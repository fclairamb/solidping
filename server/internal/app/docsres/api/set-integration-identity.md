# Set a member's identity on an integration

`PUT /api/v1/orgs/{org}/integrations/{uid}/identities/{userUid}`

Records an admin-chosen mapping between an organization member and a workspace user. The external id may be claimed by at most one member per integration. Admin only.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | Channel (connection) UID |
| `userUid` | path | string (uuid) | yes | Organization member's user UID |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `externalId` | string | yes | Workspace user id to map this member to. |
| `displayName` | string | no |  |

## Responses

### 200

The stored mapping

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `userUid` | string (uuid) | yes |  |
| `email` | string | yes |  |
| `name` | string | no |  |
| `status` | string | yes | matched = the member has an identity on this integration; notFound = their email resolved to nobody in the workspace; ambiguous = the match collided with another member and was deliberately not written. One of: `matched`, `notFound`, `ambiguous`. |
| `externalId` | string | no | Provider-side identifier (Slack user id) rendered as <@id>. |
| `displayName` | string | no |  |
| `source` | string | no | auto = email auto-match; manual = an admin picked it. A re-sync never overwrites manual. One of: `auto`, `manual`. |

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

That workspace user is already mapped to another member
