# Update a user account (super admin)

`PATCH /api/v1/system/users/{uid}`

Changes a user's sign-in email without their password. The address is
trimmed and lowercased, the account's email verification is cleared,
every session of the user is signed out (the caller's own session is
kept when they edit themselves), and a notice is sent to the previous
address when email sending is configured. Records `auth.email_changed`
in each of the user's organizations. This is how the seeded
`admin@solidping.io` gets a real address. Answers `400` for a
malformed address, `404` for an unknown user and `409 CONFLICT` when
another account already uses the address.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `uid` | path | string (uuid) | yes | UID of the user to update |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `email` | string (email) | no | New sign-in email. |

## Responses

### 200

The updated user

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string | yes |  |
| `email` | string | yes |  |
| `name` | string | yes |  |
| `emailVerified` | boolean | yes |  |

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

Resource conflict

Body: an `Error` object (`title`, `code`, `detail`).
