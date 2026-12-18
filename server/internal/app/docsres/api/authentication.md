# Authentication

Authentication and token management

- [Accept an invitation](/docs/api/accept-invite.md): `POST /api/v1/auth/accept-invite`
- [Approve or deny a pending device authorization request](/docs/api/respond-to-device-consent.md): `POST /api/v1/auth/device/consent`
- [Change (or set) the authenticated user's password](/docs/api/change-password.md): `POST /api/v1/auth/change-password`
- [Confirm a pending registration with an emailed token](/docs/api/confirm-registration.md): `POST /api/v1/auth/confirm-registration`
- [Confirm and enable TOTP two-factor authentication](/docs/api/confirm-2-fa.md): `POST /api/v1/auth/2fa/confirm`
- [Create Personal Access Token for organization](/docs/api/create-token.md): `POST /api/v1/orgs/{org}/tokens`
- [Delete the authenticated user's account](/docs/api/delete-me.md): `DELETE /api/v1/auth/me`
- [Download the authenticated user's personal data](/docs/api/export-me.md): `GET /api/v1/auth/me/export`
- [Get current user info](/docs/api/get-current-user.md): `GET /api/v1/auth/me`
- [Inspect an invitation by token](/docs/api/get-invite.md): `GET /api/v1/auth/invite/{token}`
- [List all user's tokens across orgs](/docs/api/list-all-tokens.md): `GET /api/v1/auth/tokens`
- [List configured auth providers](/docs/api/list-auth-providers.md): `GET /api/v1/auth/providers`
- [List user's tokens for an organization](/docs/api/list-org-tokens.md): `GET /api/v1/orgs/{org}/tokens`
- [Login with email/password](/docs/api/login.md): `POST /api/v1/auth/login`
- [Logout current session](/docs/api/logout.md): `POST /api/v1/auth/logout`
- [Look up a pending device authorization request by user code](/docs/api/get-device-consent.md): `GET /api/v1/auth/device/consent`
- [Poll for the device authorization result (RFC 8628 token endpoint)](/docs/api/poll-device-token.md): `POST /api/v1/auth/device/token`
- [Redeem a federated-login handoff code](/docs/api/exchange-handoff-code.md): `POST /api/v1/auth/handoff/exchange`
- [Refresh access token](/docs/api/refresh-token.md): `POST /api/v1/auth/refresh`
- [Request a password reset email](/docs/api/request-password-reset.md): `POST /api/v1/auth/request-password-reset`
- [Revoke API token](/docs/api/revoke-token.md): `DELETE /api/v1/auth/tokens/{tokenUid}`
- [Self-service account registration](/docs/api/register.md): `POST /api/v1/auth/register`
- [Set a new password using a reset token](/docs/api/reset-password.md): `POST /api/v1/auth/reset-password`
- [Sign in with Telegram callback](/docs/api/telegram-callback.md): `GET /api/v1/auth/telegram/callback`
- [Start a device authorization request (RFC 8628)](/docs/api/start-device-authorization.md): `POST /api/v1/auth/device`
- [Start enabling TOTP two-factor authentication](/docs/api/setup-2-fa.md): `POST /api/v1/auth/2fa/setup`
- [Start registering a passkey](/docs/api/begin-passkey-registration.md): `POST /api/v1/auth/passkeys/register/begin`
- [Start Sign in with Telegram](/docs/api/telegram-login.md): `GET /api/v1/auth/telegram/login`
- [Switch organization context](/docs/api/switch-org.md): `POST /api/v1/auth/switch-org`
- [Update the authenticated user's profile](/docs/api/update-me.md): `PATCH /api/v1/auth/me`
