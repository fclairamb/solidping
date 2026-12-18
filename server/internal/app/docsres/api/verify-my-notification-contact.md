# Send a verification code to a phone contact

`POST /api/v1/orgs/{org}/users/me/notification-contacts/{contactUid}/verify`

Issues a 6-digit code (10-minute expiry, rate-limited to 3/hour per contact) and sends it via the organization's default Twilio connection. Only phone contacts can be verified.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `contactUid` | path | string | yes | Notification contact UID |

## Responses

### 204

Code sent

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 422

No SMS provider configured for this organization

### 429

Verification code requested too recently
