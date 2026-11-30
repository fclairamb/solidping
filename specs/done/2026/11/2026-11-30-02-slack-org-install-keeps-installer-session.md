---
model: opus
effort: high
---

# A Slack install started inside an org swaps the session and splits the workspace across orgs

GitHub Issue: https://github.com/fclairamb/solidping-business/issues/128

## Source

Production logs and a session replay (server v0.60.0). The owner of an org (`acme`) clicks
"Install Slack app" on the integrations page. The OAuth round trip completes, but:

- the Slack identity's email is not the SolidPing login email, so the callback creates a
  **new** user from Slack, files a pending membership request to `acme` and hands the browser
  session to that new, org-less user. The owner lands on `/d/no-org?membershipPending=acme`,
  signed in as someone else, with no way back;
- reloading the callback is rejected (`invalid OAuth state`), so the user tries again from
  the public install route; that install creates a **second org** (`acme-2`) from the Slack
  team, owned by the new user;
- the workspace now has a `slack` connection in both orgs, but only `acme-2` is recorded as
  its home org, so every slash command and event is routed to the empty `acme-2` while the
  checks live in `acme`.

The report is right on all three points (verified in the code below).

## Problem

1. **The org-scoped install forgets who started it.**
   `BuildInstallURLForOrg` (`server/internal/integrations/slack/handler.go:166`) runs behind
   `RequireAuth` + `RequireOrgAccess`, but `BuildOrgInstallURL` / `BuildInstallURL`
   (`service.go:389-444`) only store `source`, `channelUid` and `installOrg` in the state
   payload, not the caller's user uid. `HandleOAuthCallback` (`service.go:480`) then resolves
   the user from the Slack email (`findOrCreateUser`, `service.go:962`): a mismatch creates
   a user (`createUserFromSlack`, `service.go:1027`), and `CompleteOrgLogin` (`service.go:518`)
   leaves it pending with a membership request. `OAuthCallback` (`handler.go:233-266`) hands
   that user's tokens to the dashboard through `auth.RedirectWithHandoff`, replacing the
   session of the member who clicked.
2. **The org-scoped install never records a home org.** `resolveOrganizationForOAuth`
   (`service.go:622`) returns the target org directly when `installOrg` is set, so the
   `organization_providers` row is only written by `findOrCreateOrganizationByTeamID`
   (`service.go:907`), i.e. on the public path. `createOrUpdateConnection` (`service.go:838`)
   creates the connection without linking the team.
3. **The public install creates a duplicate org.** With no `organization_providers` row,
   `findOrCreateOrganizationByTeamID` creates a new org and links it, even though the team
   already has a connection in another org. `GetConnectionByTeamID` (`service.go:325`) then
   prefers that new home org over the connection that existed first.
4. Data already split this way stays split: nothing repairs a team whose home org has
   connections elsewhere.

## Why a spec

- Correctness hinges on **authorization scope**: whose session the callback mints, and when
  a Slack identity may be linked to an existing user.
- Several subsystems: install state, OAuth callback, auth handoff, org/team linking, inbound
  routing, plus a **data repair** for workspaces already split.
- Over ~150 changed lines with tests.

## Proposal

### 1. Carry the installer in the org-scoped state

- `BuildInstallURLForOrg` reads the authenticated user (`mw.GetUserFromContext`) and passes
  its uid to `BuildOrgInstallURL`, which stores it under a new payload key
  `payloadKeyInstallUser = "installUser"`. The public `Install` route never sets it.
- In `HandleOAuthCallback`, when both `installOrg` and `installUser` are present:
  - load that user (must exist, not deleted) and check it is still a member of the target org
    with a role allowed to manage integrations (re-check at callback time, the state lives
    for `installStateTTL`); otherwise fail with `ErrInvalidState`-style error
    `install_not_authorized`, no session change;
  - **do not** call `findOrCreateUser` or `CompleteOrgLogin`: no new user, no membership
    request;
  - link the Slack identity (`user_providers`, slack, `userInfo.Sub`) to that user only when
    the Slack user id is not linked to anyone (after `auth.ResolveLinkedUser` healing). If it
    is linked to another live user, keep both untouched and log it;
  - the result carries no tokens: `OAuthCallback` redirects straight to `landingPath(result)`
    (the dashboard still holds the member's session), skipping `RedirectWithHandoff`.
- The public route (no `installUser`) keeps today's behaviour.

### 2. Record the home org on org-scoped installs

After the connection is created/updated for an org-scoped install, if the team has no live
`organization_providers` row, insert one for the target org (`provider_name` = team name).
The unique index `idx_org_providers_type_id` makes it race-safe: on a unique violation, keep
the existing row. Never overwrite an existing home org.

### 3. Public install: reuse the org that already holds the team

In `findOrCreateOrganizationByTeamID`, before creating an org, look for live `slack`
connections with this `team_id` (`ListChannelsByProperty`). If there are any, use the org of
the oldest one, record it as home org (same insert-if-absent as above), and go through the
normal `CompleteOrgLogin` admission (which may leave the user pending on that org's
request-access page). Only create an org when the team is connected nowhere.

### 4. Repair already split workspaces

A one-shot, idempotent startup job (or migration-time Go fix, following the repo's existing
data-repair pattern) for each Slack team whose home org was **created from Slack** after
another org already had a connection for that team, and whose home org has **no checks**:
point the `organization_providers` row at the oldest connected org. Do not delete the extra
org, connection or user (data deletion stays a human decision); log every repaired team at
`Info` with the uids only. Skip any team that does not match all conditions.

### 5. Tests (Go, `server/internal/integrations/slack/`)

- Org-scoped install where the Slack email differs from the member's email: no user created,
  no membership request, Slack identity linked to the member, no handoff tokens, redirect to
  the connection page.
- Same, with the Slack id already linked to another user: link untouched, install succeeds.
- Org-scoped install by a user who lost membership before the callback: rejected, no change.
- Org-scoped install on a team with no home org writes `organization_providers`; one with a
  home org leaves it untouched.
- Public install for a team connected in `acme` with no home org: no new org, `acme` becomes
  home org, `GetConnectionByTeamID` routes to it.
- Repair: a split team as described is re-pointed; a team whose newer org has checks is left
  alone; running twice is a no-op.

### 6. Dashboard

No new surface. Check that `auth.slack.complete` / the integration landing handle a plain
redirect (no handoff code) for the org-scoped case; an e2e test stays optional since the
OAuth round trip cannot run against real Slack.

## Open questions

1. **Slack id already linked to another SolidPing user on an org-scoped install: link or
   refuse?** Recommended: install the bot anyway and leave the identity link as is (log
   only). Trade-off: the member's Slack mentions stay mapped to the other account until they
   fix it, but no account is silently re-linked.
2. **Repair scope: re-point only, or also soft-delete the empty duplicate org?** Recommended:
   re-point only. Trade-off: an empty org lingers for its owner to delete, but no data is
   removed automatically.

## Resolved open questions

1. Slack id already linked to another SolidPing user on an org-scoped install: install the bot
   anyway and leave the existing identity link untouched (log only); never re-link silently.
   (autopilot: recommended answer)
2. Repair scope: re-point the home org only; do not soft-delete the empty duplicate org.
   (autopilot: recommended answer)

## Closing the issue

This spec closes fclairamb/solidping-business#128. The implementing PR body **must** carry
`Closes fclairamb/solidping-business#128` so the squash-merge closes it. When the spec is
archived to `specs/done/`, verify the issue is closed and, if the merge did not close it,
close it by hand:

    gh issue close 128 --repo fclairamb/solidping-business --comment "Implemented by <PR or commit>; spec: <archived spec path>"
