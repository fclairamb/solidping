# Poll for the device authorization result (RFC 8628 token endpoint)

`POST /api/v1/auth/device/token`

## Authentication

None, public endpoint.

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `grant_type` | string | yes | One of: `urn:ietf:params:oauth:grant-type:device_code`. |
| `device_code` | string | yes |  |
| `client_id` | string | no |  |

## Responses

### 200

The request was approved; the personal access token is delivered exactly once

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `access_token` | string | yes | A solidping personal access token, usable directly as a bearer credential. |
| `token_type` | string | yes | One of: `Bearer`. |

### 400

RFC 6749 §5.2 error envelope carrying an RFC 8628 error code (authorization_pending, slow_down, expired_token, access_denied, invalid_request, unsupported_grant_type)

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `error` | string | yes | One of: `authorization_pending`, `slow_down`, `expired_token`, `access_denied`, `invalid_request`, `unsupported_grant_type`. |
| `error_description` | string | no |  |
