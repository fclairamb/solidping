# List configured auth providers

`GET /api/v1/auth/providers`

## Authentication

None, public endpoint.

## Responses

### 200

Configured providers plus registration/passkey availability

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of AuthProvider | no |  |
| `data[].name` | string | no |  |
| `data[].type` | string | no |  |
| `registrationEnabled` | boolean | no |  |
| `passkeysEnabled` | boolean | no |  |
| `localLogin` | boolean | no | False while local password login is switched off (`auth.local_login.enabled`): the login page hides the email/password form, the forgot-password and sign-up links. |
