---
model: opus
effort: high
---

# Bind the dashboard Slack install state to the browser that minted it

## Problem

Found by the security scan of 2026-12-01 (finding BC5).

Severity: Medium. Who can trigger it: any member with the `user` role in some org (on SaaS anyone, with an org of their own), plus one person who completes a Slack OAuth consent from a link the attacker sends them (the consent page is Slack's genuine page for the SolidPing app).

- `POST /orgs/:org/integrations/slack/install-url` (`server/internal/integrations/slack/handler.go:166`, `BuildOrgInstallURL` at `service.go:455`) stores the org, the optional channel and the minting user (`installUser`) in a server-side state. `oauthstate.Validate` (`server/internal/oauthstate/oauthstate.go:90`) only checks the nonce: whoever opens the authorize URL completes the install, the minter's browser is not required.
- `completeMemberInstall` (`install_member.go:23`) then acts on the minter's authority with the completer's Slack grant:
  - the completer's workspace bot token is written into the minter's org (`createOrUpdateConnection`, or `updateExistingChannel`): the attacker's org can post as the bot in the victim's workspace and ingest what it reads there. This part predates #1134: the org-scoped install always wrote the connection into the state's org.
  - New in #1134: `linkInstallerIdentity` (`install_member.go:138`) links the completer's Slack user ID to the minter's SolidPing account when it was unlinked. In that org the completer's Slack chat-ops then run as the attacker's account, and the attacker's paging contacts can target the completer.
  - New in #1134: `ensureHomeOrg` (`install_member.go:190`) records the minter's org as the completer's workspace home org, so later Slack sign-ins and installs from that workspace are routed into, and may be auto-admitted to, the attacker's org (see also BC6, spec `2026-12-01-11`).

This is not the login-CSRF class ruled out before (T4: an attacker logging a victim into the attacker's account). Here the victim's workspace credentials and identity are attached to the attacker's org and account.

## Proposal

1. When minting the org-scoped install URL, also set a random binding value in an `HttpOnly`, `Secure`, `SameSite=Lax` cookie scoped to the callback path (`/api/v1/integrations/slack/oauth`), and store its SHA-256 in the state payload (`service.go:412`, `payloadKey…`). dash0 calls the endpoint with `fetch` on the same origin, so the browser keeps the cookie; Slack's redirect back is a top-level GET, so `Lax` sends it.
2. In `HandleOAuthCallback` (`service.go:516`), for a state carrying `installUser`, require the cookie and a constant-time match of its hash before `completeMemberInstall`; refuse with the existing `state_invalid` redirect otherwise, before the code exchange. Clear the cookie on the callback either way.
3. Defense in depth, independent of 1-2: in `linkInstallerIdentity`, only link when the Slack identity's verified email equals the installing member's verified email; otherwise skip the link (the member can still link from Account → Notifications).
4. Check the Discord dashboard install (`server.go` `install-url` route for Discord) and the Teams bot install for the same unbound-state shape; apply the same binding if they write credentials or identities into the minter's org.
5. Changelog entry: the install link only works in the browser that requested it.

## Tests

- `integrations/slack`: a member-install callback with a valid state and no binding cookie (or a cookie with another value) is refused with `state_invalid`, performs no code exchange, writes no connection, identity link or home org; fails before the fix. Positive control: the same callback with the minting browser's cookie completes the install as today.
- `linkInstallerIdentity`: a completion whose Slack email differs from the member's verified email creates no `user_providers` row; a matching email still links (positive control).
- dash0 e2e (if the install is covered by an existing spec): the dashboard install flow still lands on the connection page.

## To verify

- That the dev proxy (`make dev`, Vite) and custom domains keep the cookie on the callback host: the callback is always served on `server.base_url`, check the install-url request is made on the same host.
