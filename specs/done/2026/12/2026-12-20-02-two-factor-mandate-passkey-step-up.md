---
model: opus
effort: high
---

# The org "Require two-factor" setting lets a passkey-only member sign in with the password alone

## Problem

Found by the security scan of 2026-12-20 (finding N2).

Severity: Medium. Who can exploit it: someone who has the password of a member of an organization that requires two-factor authentication, when that member enrolled a passkey but no authenticator app (TOTP) and still has a password, a directory (LDAP) account or an SSO identity. It affects every release since v0.69.0, which shipped the setting (spec `specs/done/2026/12/2026-12-13-10-org-require-two-factor.md`).

- The setting counts a passkey as a second factor. The docs say "A second factor is an authenticator app (TOTP) or a passkey" (`web/docs/docs/configuration/authentication.md:727`). `HasSecondFactor` returns true for any non-deleted passkey (`server/internal/handlers/auth/two_factor_requirement.go:33-62`). The gate then never blocks such a member: `TwoFactorEnrollmentRequired` is `OrgRequiresTwoFactor && !HasSecondFactor` (`two_factor_requirement.go:150-156`), checked in `RequireAuth` (`server/internal/middleware/auth.go:183-189`) and on the other auth path (`auth.go:434`).
- Sign-in only asks for a second factor when TOTP is on:
  - password and LDAP: `if user.TOTPEnabled` (`server/internal/handlers/auth/service.go:896`), otherwise `completeLogin` mints the session;
  - every federated connector: `if user.TOTPEnabled` (`join_policy.go:391`) and the parallel branch (`join_policy.go:441-450`).
- So a member with a passkey and no TOTP who signs in with a password, LDAP or SSO gets a full session in the org with no second factor. The member counts as compliant, and the docs promise the opposite ("A sign-in through an identity provider (OIDC, SAML, LDAP, OAuth) still needs a SolidPing second factor", `authentication.md:743`).
- Impact: the setting exists so that a stolen password is not enough (ISO 27001 Annex A 8.5, per the spec above). For these members it is. Enrolling a passkey even makes it worse: before it, a member without a second factor was blocked by the gate. Once a passkey is registered, a password-only sign-in has full access.
- A passkey sign-in itself is fine: the passkey is the strong factor (`authentication.md:720`).

## Proposal

1. Record on the session whether it proved a second factor at sign-in. Add a claim next to `AuthTime` (`service.go:312-318`), for example `MFA bool`. It is true for a passkey sign-in (`passkey_service.go:472`, `AuthMethodPasskey`) and after a TOTP or recovery code (`completeLoginAfter2FA`, `service.go:5745`). It is false for a password, LDAP or federated sign-in completed without a code. `Refresh` (`service.go:1653`), `switch-org` and the auth handoff keep the value of the session they come from. They never upgrade it.
2. Change the gate: for an org that requires 2FA, a session is compliant when its claim says it proved a second factor. A session without it:
   - for a user with no factor at all: the current `TWO_FACTOR_REQUIRED` enrollment flow, unchanged;
   - for a user with a passkey and no TOTP: a new code (for example `TWO_FACTOR_STEP_UP_REQUIRED`), with the same exempt paths plus a passkey step-up endpoint that verifies an assertion for the signed-in user and returns a session with the claim set. dash0 shows the passkey prompt on that code.
   - TOTP users are challenged at sign-in already, so their sessions carry the claim.
3. Personal access tokens and OAuth (MCP) tokens are not interactive sign-ins. Keep today's rule for them (allowed when the user has a second factor) and say so in the docs.
4. Update `authentication.md` (the "Requiring two-factor authentication" section): a member with only a passkey who signs in another way is asked for the passkey before reaching the org. Add the version that ships it.

## Tests

- `server/internal/handlers/auth`: an org requiring 2FA and a member with a password and a passkey, no TOTP. A password login, then `GET /orgs/:org/checks`, answers 403 with the step-up code. It answers 200 before the fix, so the test fails there. Positive control: the same member signing in with the passkey gets 200, and a TOTP member who passed the code gets 200.
- The same for the LDAP path and one federated connector (OIDC test double).
- Refresh: a session minted by password and refreshed is still refused. A passkey session refreshed is still allowed.
- Step-up: a valid passkey assertion for another user, or one with a reused challenge, is refused.
- Org that does not require 2FA: a password login of the same member still gets 200 (no behaviour change).
- dash0 Playwright: the passkey prompt appears on the step-up code and leads back to the page.

## Open questions

- Should a password sign-in of a passkey-only member be challenged for a passkey at login, even in orgs without the requirement? Recommended: no. Keep the change scoped to orgs that require 2FA, as above. A user-level "always ask my passkey" option can come later.

## Resolved open questions

- Passkey challenge at password sign-in outside orgs that require 2FA: do not add it. Keep the change scoped to orgs that require two-factor authentication; a user-level "always ask my passkey" option is out of scope. (autopilot: recommended answer)
