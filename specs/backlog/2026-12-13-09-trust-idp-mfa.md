---
model: opus
effort: high
---

# Optionally trust the identity provider's MFA for the org 2FA requirement

**Status:** backlog. Split out of `specs/todos/2026-12-13-07-org-require-2fa.md` (issue #1433),
which asks members who sign in through an IdP for SolidPing's own TOTP or passkey as well.

## Problem

Organizations that sign in through their own IdP (OIDC, SAML) usually enforce MFA there already.
Asking for a second SolidPing factor on top is friction, and a common reason to turn the requirement
off altogether, which is worse for everyone.

## Proposal (to refine)

- A setting next to "Require two-factor authentication": "Accept the identity provider's MFA". When
  on, a federated sign-in counts as a two-factor session (`mfa` claim of spec 07) when the IdP says
  it used MFA:
  - OIDC: the ID token's `amr` claim contains `mfa`, `otp`, `hwk`, `swk` or `fido` (RFC 8176), or
    `acr` equals a value the operator configures; request it with the `acr_values` parameter when
    configured.
  - SAML: `AuthnContextClassRef` in the assertion matches a configured list (for example
    `...:MultiFactor`, or the IdP's own class), and request it with `RequestedAuthnContext`.
  - LDAP and social providers (Google, GitHub...): never, they do not tell us.
- Recorded method: `oidc+idp_mfa` / `saml+idp_mfa`, so the audit trail and the access review show
  that the second factor was the IdP's.
- Where it lives: OIDC and SAML are single global instances today (`config/saml_auth.go`), so the
  trust is a system setting first. Per-org IdPs (see `2026-09-23-03-org-enforced-sso-provider.md`)
  would make it per org.

## Open questions

- Should an org be able to trust the IdP when the instance operator configured the IdP? In SaaS the
  IdP is SolidPing's choice, not the org's, so probably system-level only.
- Users enrolled in SolidPing's TOTP who sign in through a trusting IdP: still ask for TOTP (today's
  behaviour, user choice) or skip it?
- Combination with "org enforces an SSO provider": trusting the IdP only makes sense once that
  provider is the only way in, otherwise a password sign-in still needs a SolidPing factor.
