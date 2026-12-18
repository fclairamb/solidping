# Start a device authorization request (RFC 8628)

`POST /api/v1/auth/device`

## Authentication

None, public endpoint.

## Request body

Optional.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `clientName` | string | no | Label shown to the approving user on the consent page. |
| `clientId` | string | no | Accepted for OAuth compatibility and ignored. |

## Responses

### 200

Device authorization request opened

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `device_code` | string | yes | The client's secret — the real capability. Never displayed in a browser. |
| `user_code` | string | yes | Short human-typed code, displayed as XXXX-XXXX. |
| `verification_uri` | string | yes |  |
| `verification_uri_complete` | string | yes |  |
| `expires_in` | integer | yes |  |
| `interval` | integer | yes | Minimum seconds between polls; polling faster earns slow_down. |

### 422

Validation error

Body: an `Error` object (`title`, `code`, `detail`).
