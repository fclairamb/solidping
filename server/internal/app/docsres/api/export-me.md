# Download the authenticated user's personal data

`GET /api/v1/auth/me/export`

Returns the personal data held about the caller as JSON, served as a
file download (GDPR rights of access and portability): profile,
organizations and roles, notification contacts, linked identity
providers, passkeys, tokens and their dates, preferences and signup
attribution. Never includes a secret: no password hash, 2FA seed,
recovery code, passkey public key or token value. The data of an
organization (checks, incidents...) is exported by the organization.
The export spans every organization of the account, so a personal
access token (bound to one organization) gets 403 PAT_FORBIDDEN: use a
session token.

## Authentication

`Authorization: Bearer <token>`.

## Responses

### 200

The account's personal data

Content type: `application/json`

Type: `object`

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).
