---
model: opus
effort: medium
---

# Only an org admin can make a Slack workspace the org's home workspace (and so arm workspace auto-join)

## Problem

Found by the security scan of 2026-12-01 (finding BC6).

Severity: Medium. Who can trigger it: a member with the `user` role in the target org (not an admin), plus a Slack workspace they control.

- `POST /orgs/:org/integrations/slack/install-url` sits on `orgGroup` (`RequireOrgWrite`, the `user` role), and `authorizeMemberInstall` (`server/internal/integrations/slack/install_member.go:93`) re-checks the same `user` floor at callback time.
- New in #1134 (9657260b, unreleased): `completeMemberInstall` calls `ensureHomeOrg` (`install_member.go:66`, `:190`), which records the org as the home org of the installed workspace whenever that workspace has none.
- The home-org link is what join rule 4 trusts (`server/internal/handlers/auth/join_policy.go:263`, `slackWorkspaceAdmits` at `:758`): anyone who later completes a Slack sign-in or a public install with an account of that workspace is admitted to the org as `user`, with a session. `registration.slack_workspace_auto_join` is enabled when absent (`join_policy.go:32`, `:814`), and only admins can change it.
- Net effect: a `user`-role member can admit any number of accounts they create in their own workspace, without an invitation (admin-only, `server.go:1024`), without the org's email pattern and without admin approval; only the seat cap applies. The org's inbound Slack routing also moves to that workspace binding without any admin action.

## Proposal

1. `install_member.go` `completeMemberInstall`: call `ensureHomeOrg` only when the installing member is an org admin (or a super admin). A `user`-role install still connects the workspace and keeps its bot token, but records no home org; log at info level that the home org was not recorded and why.
2. Audit: record an audit event when a home org is recorded or re-pointed (`ensureHomeOrg`, `repairTeamHomeOrg`), naming the team ID and the acting user, so admins can see it in the audit log.
3. Docs (`web/docs/docs/configuration/authentication.md`, the Slack auto-join section): say that auto-join is armed by an admin's install or by an org created from Slack, and how to turn it off.
4. Coordinate with the fix of GHSA-f2m3-h32r-f999 (spec `2026-12-01-06`, PR #1162) and BC5 (spec `2026-12-01-10`), which touch the same functions.

## Tests

- `integrations/slack`: a member install completed by a `user`-role member for a workspace with no home org connects the workspace but records no `organization_providers` row; fails before the fix. Positive control: the same install by an admin records the home org.
- `handlers/auth`: after a `user`-role install, a Slack login attested for that workspace is not auto-admitted (it falls through to a membership request); after an admin install it is (positive control).

## Resolved open questions

- A `user`-role member can still install the Slack app (it is how members wire notifications), but their install never records the home org. (autopilot: recommended answer)

### Original question

- Should a `user`-role member be able to install the Slack app at all? Recommended: yes (it is how members wire notifications), but without the home-org side effect, as proposed.
