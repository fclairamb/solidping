# List member identity mappings for an integration

`GET /api/v1/orgs/{org}/integrations/{uid}/identities`

Returns every organization member together with their identity on this integration (e.g. their Slack user id on the connected workspace). Identities are used to mention the on-call person in channel alerts; they are never used for paging. Read-only and cheap: this never calls out to the provider. Slack-only — other integration types return 400.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | Channel (connection) UID |

## Responses

### 200

Per-member mapping status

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

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
