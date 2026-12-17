# Access review report

`GET /api/v1/orgs/{org}/access-review`

Security view of the organization's active members for periodic access reviews (ISO 27001 A.5.18): role, sign-in methods, second factor, last sign-in and the personal access tokens and OAuth/MCP grants each member holds in this organization. One row per member, sorted by email. `?format=csv` returns the same rows as a `text/csv` attachment (`access-review-<org>-<YYYY-MM-DD>.csv`); cells that a spreadsheet would read as a formula get a leading `'`. Reading the report is not an audit event. Admin only.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `format` | query | string | no | One of: `json`, `csv`. Default: `"json"`. |

## Responses

### 200

The report (JSON), or a CSV attachment with `format=csv`

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of AccessReviewRow | yes |  |
| `data[].userUid` | string | yes |  |
| `data[].email` | string | yes |  |
| `data[].name` | string | yes |  |
| `data[].role` | string | yes | One of: `owner`, `admin`, `user`, `viewer`. |
| `data[].roleSource` | string, nullable | yes | Who granted the role (`oidc_group`), null for a local grant. |
| `data[].signInMethods` | array of string | yes |  |
| `data[].twoFactor` | object | yes |  |
| `data[].twoFactor.enabled` | boolean | yes |  |
| `data[].twoFactor.totp` | boolean | yes |  |
| `data[].twoFactor.passkeys` | integer | yes |  |
| `data[].joinedAt` | string (date-time) | yes |  |
| `data[].userCreatedAt` | string (date-time) | yes |  |
| `data[].lastSignInAt` | string (date-time), nullable | yes |  |
| `data[].lastActiveAt` | string (date-time), nullable | yes |  |
| `data[].tokens` | AccessReviewCredentials | yes |  |
| `data[].tokens.active` | integer | yes |  |
| `data[].tokens.lastUsedAt` | string (date-time), nullable | yes |  |
| `data[].oauthGrants` | AccessReviewCredentials | yes |  |
| `data[].oauthGrants.active` | integer | yes |  |
| `data[].oauthGrants.lastUsedAt` | string (date-time), nullable | yes |  |
| `data[].invitedBy` | object, nullable | yes |  |
| `data[].invitedBy.uid` | string | yes |  |
| `data[].invitedBy.email` | string | yes |  |
| `lastReview` | object, nullable | yes |  |
| `lastReview.completedAt` | string (date-time) | yes |  |
| `lastReview.completedBy` | object, nullable | yes |  |
| `lastReview.completedBy.uid` | string | yes |  |
| `lastReview.completedBy.email` | string | yes |  |
| `generatedAt` | string (date-time) | yes |  |

Content type: `text/csv`

Type: `string`

### 400

Unknown `format`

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
