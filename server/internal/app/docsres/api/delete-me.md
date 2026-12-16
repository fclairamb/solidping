# Delete the authenticated user's account

`DELETE /api/v1/auth/me`

Deletes the caller's own account (GDPR right to erasure). The body
re-types the account's email to confirm. In one transaction the
notification contacts, identity-provider links, passkeys, tokens and
memberships are deleted, and the account's email, name, avatar,
password hash, 2FA material, preferences and signup attribution are
erased. Every session ends. Incidents and audit events that name the
user keep pointing at the now anonymous account.

Refusals: `400 VALIDATION_ERROR` when the email does not match,
`409 CONFLICT` while the user is the only owner of an organization
(the message names them: delete them or make someone else owner
first), `403` for a personal access token, an impersonation token or
the shared demo account.

## Authentication

`Authorization: Bearer <token>`.

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `email` | string | yes | The account's email, typed again to confirm. |

## Responses

### 204

Account deleted

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 409

Resource conflict

Body: an `Error` object (`title`, `code`, `detail`).

### 422

Validation error

Body: an `Error` object (`title`, `code`, `detail`).
