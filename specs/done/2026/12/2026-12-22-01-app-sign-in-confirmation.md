---
model: opus
effort: high
---

# Any app on the phone can start the mobile sign-in itself and collect the user's session

## Problem

Found by the security scan of 2026-12-22 (finding N1).

Severity: Medium. Who can trigger it: another app installed on the victim's phone, with no special permission. It needs the victim to have an account on the server through a federated provider (Google, GitHub, OIDC, SAML...). The SolidPing app does not have to be installed.

- A provider login started with `redirect_uri=/d/auth/app?client=<android|ios>&challenge=<S256>` ends on `io.solidping.app://auth?code=...` (`server/internal/handlers/auth/app_sign_in.go:35-38`, `RedirectWithHandoff` in `join_policy.go:1032-1073`). The code is redeemed with the verifier of that challenge (`handoff_exchange.go:63-71`).
- The comment above the table (`app_sign_in.go:30-32`) says another app that claims the scheme "gets a code it cannot redeem: it has no verifier". That holds only when the SolidPing app started the sign-in. PKCE binds the code to whoever *started* the login, and nothing checks who that is: the start URL is public, and the client name and the challenge are plain query parameters.
- So another app can start the login with a challenge of its own, declare the same custom scheme, receive the code and redeem it. PKCE passes, because the verifier is its own. Custom schemes have no owner on Android. On iOS, an app that opens the system sign-in window names the callback scheme itself.
- Nothing on our side stops to ask the user:
  - The callback redirects at once: no page says that an app is about to receive a session.
  - The provider often shows nothing either. A user with one signed-in account who already approved SolidPing can go through without a prompt: `buildGoogleAuthURL` (`google.go`) sends no `prompt`.
- Impact: a full session (access and refresh token) as the victim, in their organizations, with their role. An account with SolidPing 2FA is protected: the code then carries only the 2FA challenge.
- RFC 8252, section 8.6 describes this client impersonation. It asks for user consent whenever the redirect does not prove which app receives it, which is the case of a custom scheme.
- The two neighbouring designs do not have the flaw:
  - Before #1710, Android used a verified App Link, which only the app signed with the listed key receives. iOS already used the custom scheme.
  - The device flow has a consent page, and its redirect mode returns to an address only one extension can read (`device_redirect.go:20-41`).
- Not released: #1707 (c6427909a) and #1710 (1df711adc) are in no tag. The release PR for v0.74.0 contains both, so this should be fixed before that release if possible. The flaw is live on a server as soon as it runs this code, whether or not the SolidPing app has shipped.

## Proposal

1. In `RedirectWithHandoff` (`join_policy.go`), when `parseAppSignIn` matches, do not issue the code or redirect to the app. Store the outcome as a pending app sign-in: sealed like a handoff payload, single use, about 5 minutes. Send the browser to a confirmation page of the dashboard.
2. Bind the pending entry to that browser with a random value in an `HttpOnly`, `Secure`, `SameSite=Lax` cookie limited to the confirm endpoints. Never put it in the URL. This cookie is not a session and gives access to nothing else.
3. The confirmation page (dash0, usable on a phone, texts in every locale) shows the account email and says plainly what happens: "Sign in to the SolidPing app on this phone as alice@acme.com? Continue only if you just tapped Sign in in the SolidPing app." Buttons: Continue and Cancel. Continue is never triggered automatically.
4. Continue is a POST that consumes the pending entry, issues the handoff code (60 s, with the challenge, as today) and returns the app redirect. Cancel consumes the entry, revokes the session it held and returns to the app with `error=access_denied`.
5. Create the session only at Continue if the provider outcome allows it. Otherwise the refresh token of an abandoned entry must be revoked when the entry expires.
6. Correct the comments of `app_sign_in.go` and the section "Sign-in started by a mobile app" of `wiki/features/sso.md`: PKCE protects a code that is intercepted, the confirmation protects against another app that starts the login.
7. Declare the new routes in `openapi.yaml`. They are public: add them to the demo guard table (`demo_guard_route_table_test.go`) with the reason.

A verified App Link for the store build would be stronger on Android, and can come on top later. It does not replace the confirmation: builds signed with another key, and iOS, still use the custom scheme.

## Tests

- `server/internal/handlers/auth/app_sign_in_test.go`:
  - regression: a provider callback for an app sign-in never answers with the app redirect or a code, for each client. It fails before the fix.
  - regression: the confirm endpoint without the cookie, or with the cookie of another pending entry, delivers nothing.
  - the pending entry is single use, expires, and Cancel leaves no usable refresh token.
  - positive control: callback, then Continue with the cookie, then the exchange with the right verifier returns a session. A wrong verifier still burns the code.
  - positive control: an ordinary dashboard login still redirects straight to `/d/auth/complete`.
  - a 2FA account still gets only its challenge after Continue.
- `web/dash0/e2e/sso-handoff.spec.ts`: the page names the account, does nothing until Continue is tapped, and Cancel does not deliver a code.

## To verify

- The dashboard's Content-Security-Policy (`server/internal/securityheaders`, `form-action`) lets the page open the app's scheme after the POST. Navigating from the click handler with the address returned as JSON avoids a form redirect.
- Whether the system browser window of each platform keeps the cookie between the callback and the confirmation (same browser, same origin).
