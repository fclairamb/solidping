---
model: opus
effort: xhigh
---

# An organization cannot require its own SSO, nor manage its members from its identity provider (SCIM)

**Status:** backlog. Split out of
`specs/todos/2026-09-23-02-password-reset-for-sso-users.md`, which makes password
reset always available to SSO-only users. Once that lands, any member can give
themselves a password, so an org that wants "SSO only" has no way to get it.

Two parts, to ship in this order:

1. **Enforced SSO**: members can only enter the org through its provider.
2. **SCIM**: the identity provider (IdP) creates and removes the members (added 2026-12-24).

Start part 2 when a prospect or a customer asks for it: nobody had by 2026-12-24.

## Part 1: enforced SSO

### Problem

Sign-in methods are global. A user has at most one password (`users.password_hash`)
and any number of linked providers (`user_providers`), and whichever one they use
opens every org they belong to. An org cannot say "our members sign in with our
Google Workspace / our SAML IdP, nothing else".

That matters for offboarding: when the IdP disables someone, the org expects them
to lose access. Today they keep it through a password they set, or through another
provider (GitHub, for example) linked to the same user.

### Proposal (to refine)

- Org setting: an allowed-providers list (e.g. `["google"]`, `["saml"]`), empty
  meaning "anything goes" (today's behavior). Probably an org parameter, admin or
  owner-writable, shown on the org settings page next to the auto-join settings.
- Enforced when a session enters the org, not when the user authenticates: login
  is already org-scoped (`POST /auth/login` carries `org`), and org switching must
  re-check. A session obtained with a method the org does not allow is refused for
  that org with a dedicated error code (e.g. `SSO_REQUIRED`) naming the required
  provider, so dash0 can show a "Continue with Google" button instead of a generic
  403.
- The session needs to record *which* method authenticated it (password, which
  provider) so the check is possible. Today the JWT does not carry it (`Claims`,
  `server/internal/handlers/auth/service.go:176`).
- Password reset stays available (spec 2026-09-23-02), but the reset email for a
  member of an enforced org should say that org requires the provider, so the
  password isn't mistaken for a way in.

### Open questions

- Non-interactive credentials: PATs, MCP OAuth tokens, device auth (CLI). Do
  existing ones keep working? Probably yes for PATs (explicitly issued), but a PAT
  created after authenticating with a now-forbidden method is a loophole.
- Break-glass: an owner locked out when the IdP is down. Exempt owners, or require
  at least one owner who can still sign in before the setting can be saved?
- Can an admin enable it while they themselves are signed in with a forbidden
  method (self-lockout)?
- Provider identity, not just provider type: "Google" should probably mean "Google
  with a `hd` claim of acme.com", not any Google account. Same for Microsoft
  tenants. That needs the domain / tenant stored on `user_providers` or checked at
  login.
- SAML / OIDC are single global instances today (`config/saml_auth.go`). Per-org
  IdPs are the natural next step and change what "force a provider" means.
- Existing sessions when the setting is turned on: revoke them, or let them expire?

## Part 2: SCIM provisioning

### Problem

Members only change when someone signs in or when an admin edits them. A person
disabled in the IdP stays a member, keeps their seat, and their API tokens keep
working until an admin removes them. Enforced SSO blocks their next sign-in, not
the rest. SCIM 2.0 (RFC 7643, RFC 7644) is what Okta and Microsoft Entra ID use
to push these changes without a sign-in.

### Proposal

- **Scope**: one SCIM connection per org, with its own base URL
  (`/api/v1/orgs/{org}/scim/v2`) and its own bearer token: created and revoked by
  an owner, shown once, stored hashed, valid for the SCIM routes only.
- **Self-hosted first.** Free, like every feature: no plan gate.
- **Endpoints**: `Users` and `Groups` (list, get, create, PUT, PATCH, delete),
  `ServiceProviderConfig`, `ResourceTypes`, `Schemas`. Filters: `eq` and `and` on
  `userName`, `externalId`, `emails[type eq "work"]` and `displayName`. No bulk, no
  sorting. PATCH accepts `Add` / `Replace` / `Remove` in any case. Group reads
  honor `excludedAttributes=members`.
- **Users are memberships.** A SCIM user is an identity record of the org
  (`externalId`, `userName`, `active`) linked to a `users` row. It outlives the
  membership, because a deactivated user must still be returned by the API.
  - Create: add the member with the `user` role, within the seat limit.
  - `active=false` or DELETE: remove the membership, never the global account,
    which can belong to other orgs. `active=true` puts the member back.
  - SCIM never changes the email, name or password of a global account.
- **Groups are teams** (`teams`, `team_members`). A team managed by SCIM is
  read-only in the dashboard. An optional group-to-role mapping grants `viewer`,
  `user` or `admin`, never `owner`, with a new `role_source` value next to
  `oidc_group`: a role given by hand is never changed.
- **Audit**: each change goes through the existing `member.*` and `team.*` events,
  with SCIM as the actor.

### Traps (checked in the code on 2026-12-24)

- **Rejoining.** `JoinOrgViaLogin` lets a non-member back in through a pending
  invitation, the linked Slack workspace or the email pattern. A person SCIM
  deactivated must be refused by all three, with no membership request filed.
- **On-call.** `RemoveOrganizationMember` deletes the person's contacts and
  notification routes, but does not touch on-call rosters or escalation targets.
  An unattended removal can leave a shift nobody answers: notify the admins with
  the list of schedules and policies that still name the person.
- **Leftovers.** The same function leaves `team_members` rows and API tokens in
  place. They are inert without a membership and come back to life with it:
  delete the first and revoke the second on a SCIM removal, and evict the PAT
  cache (`pat_cache.go`, 5 minutes) so that access ends at once.
- **Last owner or admin.** `members.RemoveMember` refuses to remove them. SCIM must
  answer an explicit error and notify the owners, not report a success.

### Hosted version (solidping.io)

Not possible as is: OIDC, SAML and LDAP are configured once for the whole server.
It first needs an IdP per org and verified domains. Without a verified domain, an
org could provision, and so link to itself, the account of anybody.

### Acceptance

- Run against real Okta and Entra ID tenants, plus the Entra SCIM validator.
- Deactivate, then sign in with every other method: the person stays out.
- Deactivating someone who is on call notifies the admins.
- Removing the last owner is refused.
- Every route is in `openapi.yaml`, and a docs page covers the Okta and Entra setup.

### Open questions

- Library or hand-written? `elimity-com/scim` (Go, MIT) covers CRUD, PATCH and the
  discovery endpoints, not bulk or sorting. Check its maintenance and its PATCH
  behavior with Entra before choosing.
- Members who joined before SCIM: link them by verified email on the first sync,
  or ask an owner to confirm the list?
- Being listed in the Entra gallery needs OAuth client credentials instead of a
  long-lived token. A non-gallery app accepts the token, which is enough to start.

References: [Entra ID SCIM requirements](https://learn.microsoft.com/en-us/Entra/Identity/app-provisioning/use-scim-to-provision-users-and-groups),
[RFC 7644](https://www.rfc-editor.org/rfc/rfc7644).
