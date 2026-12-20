---
model: opus
effort: high
---

# One-click Connect for the browser extension (device flow with a redirect)

## Problem

The Chrome extension (`fclairamb/solidping-chrome`) signs in with the device
authorization flow of spec 2026-08-08-02: it calls `POST /api/v1/auth/device`,
opens `verification_uri_complete` in a tab and polls
`POST /api/v1/auth/device/token`. It works, but the flow is built for a terminal:

- the consent page shows a code to compare and, because the code came in the
  URL, asks to tick "I started this sign-in myself" before Approve;
- its subtitle says "Approve a sign-in request from the SolidPing command line";
- the extension polls every 5 seconds and closes the tab itself.

A browser extension can do better. `chrome.identity.launchWebAuthFlow` opens a
window and returns as soon as it navigates to
`https://<extension-id>.chromiumapp.org/...`, a URL only that extension can
receive (Firefox has the same with `browser.identity`). The goal: click
**Connect**, approve (pick the organization) in the window that opens, the
window closes, done.

The OAuth 2.1 server (`/oauth/authorize`) is not an option: its tokens are MCP
credentials, refused on the REST API (spec 2026-10-16-12), and its consent has
no organization picker.

## Proposal

Add a redirect mode to the device authorization flow, for first-party app
clients only. The consent page, the organization picker, the PAT minting and
the notification email stay those of the device flow.

### Server

- A registry of first-party app clients, in code (`internal/handlers/auth`),
  each with a client ID, a display name and its allowed redirect URIs:
  `solidping-chrome`, "SolidPing for Chrome",
  `https://hcnhhaakdkjagfnbaogeeghgfkibiphn.chromiumapp.org/` (the Chrome Web
  Store item). `SP_AUTH_APP_REDIRECT_URIS` (comma separated,
  `solidping-chrome=https://<dev-id>.chromiumapp.org/`) adds the redirect of an
  unpacked development build. Exact match, `https` only.
- Any other browser extension is accepted too (decided 2026-12-18): a redirect
  URI of the form `https://<32 letters a-p>.chromiumapp.org/` can only reach
  the extension with that ID, inside the window it opened. Such a request keeps
  its self-declared `clientName`; the consent info carries
  `redirectVerified: false` and `extensionId`, and the page shows an
  "Unverified extension" warning with the ID. The registry only decides whose
  name the server vouches for; the redirect URI, not `clientId`, picks it.
- `POST /api/v1/auth/device` accepts two optional fields, `redirectUri` and
  `codeChallenge` (S256, base64url, 43 characters): both or neither. With them,
  `redirectUri` must be a registered URI or a browser-extension one, else 400
  `invalid_request` and nothing is stored. For a registered URI the consent
  page shows the registry's name, never the request's `clientName`. The request row stores
  `redirect_uri` and `code_challenge` (migration in both databases).
- A request in redirect mode is never delivered by polling: `/device/token`
  with only `device_code` answers `invalid_grant`. On approval the server
  issues a one-time `code` (32 random bytes, stored hashed, 60 s, single use),
  and the consent response carries
  `redirectTo = redirectUri?code=...&state=<user_code>`. Deny gives
  `redirectUri?error=access_denied`.
- `POST /api/v1/auth/device/token` with `grant_type=authorization_code`,
  `device_code`, `code` and `code_verifier` returns the PAT, once, when the code
  matches the request, is unused and unexpired, and `S256(code_verifier)`
  equals the stored challenge. Any mismatch answers `invalid_grant` and burns
  the code.
- PAT, 90-day expiry, token name and the "token created" email are those of
  the device flow. Rate limits unchanged.
- Declare the new fields and the grant in `openapi.yaml`, and document the
  flow in `web/docs` (API authentication page).

Why phishing stays closed without the confirmation checkbox: an attacker who
starts a redirect-mode request and sends the link gets nothing when the victim
approves. The code goes to the victim's browser, at a URL only the real
extension receives, and is useless without the attacker's PKCE verifier, while
polling is refused for these requests.

### Dashboard (dash0)

- The consent info returns `redirectMode: true` and the registry name. Then
  the device page:
  - hides the "Enter your one-time code" card and the code comparison,
  - drops the "I started this sign-in myself" checkbox and the phishing banner,
  - says "Connect SolidPing for Chrome to your account" instead of the command
    line wording,
  - keeps the organization picker (read-only line for a one-org user), the
    request details and Deny / Approve,
  - after the decision, `window.location.assign(redirectTo)`.
- The command-line wording of the classic mode becomes neutral ("Approve a
  sign-in request from an app or the command line"), in every locale.

### Extension (separate PR in `solidping-chrome`)

- `identity` permission (no install warning).
- **Connect**: PKCE pair, `POST /api/v1/auth/device` with `clientId`,
  `redirectUri = chrome.identity.getRedirectURL()` and `codeChallenge`;
  `launchWebAuthFlow({ url: verification_uri_complete, interactive: true })`;
  read `code` from the returned URL; exchange it. A 400 on the new fields
  (older server) falls back to the polling flow.

## Tests

- Service and handler tests: redirect mode refused for an unknown client or
  URI; polling refused in redirect mode; approve returns `redirectTo` with a
  code; the exchange succeeds once; wrong verifier, reused code, expired code,
  denied request; classic mode unchanged.
- Playwright: the consent page in redirect mode has no code card and no
  checkbox, and Approve navigates to the redirect with a code.

## Open questions

- Firefox (done after v0.71): `https://<sha1 of the add-on ID>.extensions.allizom.org/`
  is accepted like a Chrome callback, and the add-on
  `browser-extension@solidping.io` is registered as "SolidPing for Firefox".
  Edge store builds already work, unverified, until their URI is registered.
