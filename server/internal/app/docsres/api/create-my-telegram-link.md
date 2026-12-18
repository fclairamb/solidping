# Mint a single-use Telegram connect link for the caller

`POST /api/v1/orgs/{org}/users/me/telegram/link`

Returns a `https://t.me/<botUsername>?start=<token>` deep link carrying
a single-use, high-entropy token (TTL 15 minutes).

Nothing is created by this call. The Telegram contact only comes into
existence when the user actually presses **Start** in Telegram and the
resulting `/start <token>` reaches the instance webhook — pressing Start
is both the proof of reachability and the opt-in, which is why this
channel has no verification code round-trip.

A replayed token is a no-op, not a second contact. Poll
`GET /api/v1/orgs/{org}/users/me/notification-routes` to observe the new
contact appear.

When Sign in with Telegram is on (`SP_TELEGRAM_LOGIN_ENABLED`), the
linked chat also signs in to the account, so this is a new sign-in
factor and needs a re-authentication: `currentPassword` when the
account has a password, otherwise a sign-in within the last 10 minutes.
Every attempt spends the per-user change-password budget, and a link
that makes the chat a sign-in method emails the account owner a
"Telegram account linked" notice. With sign-in off the body is ignored.
Refused for personal access tokens and impersonation tokens.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Request body

Optional.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `currentPassword` | string | no | The password currently on the account. Required when Sign in with Telegram is on, unless the account has no password (it then needs a sign-in within the last 10 minutes). Ignored otherwise. |

## Responses

### 201

Connect link minted

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `url` | string | yes | The t.me deep link to open, carrying the single-use token. Example: `"https://t.me/solidping_bot?start=Zm9vYmFyYmF6"`. |
| `expiresAt` | string (date-time) | yes | When the token stops working (15 minutes after minting). |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Not authenticated, or, with Telegram sign-in on, `currentPassword` is missing or wrong (error code `INVALID_CURRENT_PASSWORD`).

Body: an `Error` object (`title`, `code`, `detail`).

### 403

With Telegram sign-in on, the account has no password and the session's sign-in is more than 10 minutes old (error code `REAUTHENTICATION_REQUIRED`); or the request runs under impersonation or a personal access token.

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 429

Too many requests

Body: an `Error` object (`title`, `code`, `detail`).
