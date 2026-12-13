---
model: opus
effort: low
---

# Require a confidential client to authenticate on the refresh grant even when it omits `client_id`

## Problem

Found by the security scan of 2026-12-13 (finding NF4).

- **Severity:** Low.
- **Who can trigger it:** whoever holds a leaked refresh token of a **confidential** OAuth client, for example from client logs or a backup.

The flaw:

- On the refresh grant, `server/internal/oauth/token.go:83-94` authenticates the client only `if clientID != ""`.
- `ExchangeRefreshToken` (`server/internal/oauth/service.go:366-415`) compares a client id with the grant's binding only when one is presented (`:388-390`).
- So a request that omits `client_id` skips client authentication entirely. It rotates the grant and mints fresh tokens for the grant's client.
- The comment at `token.go:83-89` says "a confidential client cannot dodge the secret check by omitting its own client_id". That is not what the code does.
- RFC 6749 §6 requires the server to authenticate confidential clients on refresh. That is what makes a confidential client's refresh token useless without its secret.

Impact:

- For confidential clients, a stolen refresh token is enough on its own: 30 days of MCP access, renewed on each rotation.
- The client secret adds nothing.
- Public clients (most MCP clients) are unaffected. Their refresh tokens are bearer credentials by design.

## Proposal

1. In `ExchangeRefreshToken` (`service.go:388`), or in the token handler after loading the grant, read the grant's client (`grantClientID`). When that client is not public, call `AuthenticateClient(ctx, grantClientID, clientSecret)`, whether or not `client_id` was sent.
   - Keep the `oauth.enforce_client_secret` behaviour of `AuthenticateClient` (`service.go:145-167`).
   - Do the check **before** the atomic rotation (`DeleteUserToken`), so a failed authentication does not burn the grant.
2. Accept the client credentials from HTTP Basic too, which `clientCredentials` already parses, so a confidential client that sends Basic with no form `client_id` keeps working.
3. Fix the comment at `token.go:83-89`.

## Tests

In `server/internal/oauth/token_test.go` (or `service_test.go`):

- **Regression (fails before the fix):** a refresh grant of a confidential client, redeemed with no `client_id` and no secret, is refused with `invalid_client` (or `invalid_grant`), and the refresh token is still valid afterwards.
- **Positive controls:**
  - the same confidential client sending its secret, by form or Basic, rotates successfully;
  - a public client's refresh with no `client_id` still works.
- With `oauth.enforce_client_secret` off, the confidential case logs the existing warning and is accepted, like the authorization_code grant.
