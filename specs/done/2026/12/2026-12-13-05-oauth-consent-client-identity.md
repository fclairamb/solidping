---
model: opus
effort: medium
---

# Show the client name and redirect host on the MCP OAuth consent screen

## Problem

Found by the security scan of 2026-12-13 (finding NF3).

- **Severity:** Low. Consent phishing, which needs the victim to click "Approve".
- **Who can trigger it:** anyone. Dynamic client registration (`server/internal/oauth/register.go:40-121`) is unauthenticated, as the MCP spec expects, and accepts any https redirect URI.
- **Present since:** the MCP OAuth server shipped. It is not a recent regression.

The flaw:

- `redirectToConsent` (`server/internal/oauth/authorize.go:252-264`) passes `client_id`, `redirect_uri`, scope and state to the dash0 consent route.
- The consent page (`web/dash0/src/routes/orgs/$org/oauth.consent.tsx:65`) names the client with its `client_id`, a server-generated opaque id: "<client_id> is requesting access to your SolidPing organization <org>" (`locales/en/auth.json:153`).
- It never shows:
  - the `client_name` given at registration;
  - the host the authorization code will be sent to.

Attack shape:

1. An attacker registers a client whose redirect URI is on a host they control.
2. They send a signed-in member a crafted authorize link that asks for the full `mcp` scope.
3. The member sees an opaque id and the org name, and nothing that tells a known MCP client from an unknown host.
4. If the member approves, the code goes to the attacker. The attacker holds the PKCE verifier, so they get an MCP token for the victim's org, read-write for the full scope, refreshable for 30 days.

The MCP security best practices ask authorization servers to show the client identity and the redirect target on the consent screen for this reason. The device flow consent already shows the requester's IP, user agent and a warning.

## Proposal

1. Store and pass the registered `client_name`, sanitized: trimmed, control characters stripped, length capped at about 80. Either add it to the consent query in `redirectToConsent`, or have the consent page fetch it from a small authenticated endpoint. Keep the approve POST validating against the server-side client row, as it does today.
2. On the consent page, show:
   - the client name, labelled as self-declared ("calls itself …");
   - the **redirect host** (`new URL(redirect_uri).host`) in a prominent line: "After approval you will be sent to <host>";
   - a warning when the redirect is not a loopback address, for example "Only approve if you started this connection from an MCP client you trust".
3. Update every locale (`web/dash0/src/locales/*/auth.json`), and the design reference if a new primitive is needed.

## Tests

- `server/internal/oauth/authorize_test.go`: the consent redirect carries the sanitized client name. A name with control characters or 500 characters is cleaned and capped.
- dash0 unit or Playwright test (`web/dash0/e2e/` or a component test):
  - **Regression (fails before the fix):** the consent page for a client registered with `redirect_uris: ["https://evil.acme.com/cb"]` shows `evil.acme.com` and the non-loopback warning.
  - **Positive control:** a loopback client (`http://127.0.0.1:33418/callback`) shows its name and host with no warning, and Approve still completes the flow.
