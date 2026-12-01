---
model: opus
effort: high
pr: own
automerge: false
---

# Make a Slack connection's workspace identity server-owned, and stop trusting a bare team_id to pick an org

## Problem

From security advisory GHSA-f2m3-h32r-f999.

Severity: High. Who can trigger it: a member with write access to integrations in an org that already holds one genuine Slack connection. On SaaS that is anyone (own org, app installed in a free workspace of their own). The victim side only performs the normal public "Add to Slack" install of a workspace that no org has connected yet.

- `server/internal/handlers/integrations/service.go:1315` (`applyUpdateSettings`) PATCH-merges any key into a Slack connection's settings. Creating a Slack connection through this API is refused (`checkCreateTypeConstraints`, `ErrSlackManualCreate`, `service.go:662`), and the Teams bot's provider identity is restored from storage (`restoreMSTeamsBotServerFields`, `service.go:1346`), but nothing protects the Slack keys only the OAuth exchange should write: `team_id`, `team_name`, `bot_user_id`, `installed_by_user_id`, `scopes`. A member can rewrite their connection's `team_id` to another workspace's ID (workspace IDs are not secret).
- `server/internal/integrations/slack/service.go:979` (`findOrCreateOrganizationByTeamID`, added by #1134): when the workspace has no home org, the public install reuses `oldestConnectedOrg(teamID)` (`install_member.go:226`, a cross-org `ListChannelsByProperty("team_id")`). It records that org as the workspace's home org (`ensureHomeOrg`), `createOrUpdateConnection` writes the freshly granted bot token into that org's connection, and `CompleteOrgLogin` with the Slack workspace attestation admits the installer into it (`handlers/auth/join_policy.go:758`, which reads the home org just recorded). Net effect: the forging org captures the victim workspace's bot token, its installers, and all its inbound commands, events and interactions.
- `server/internal/integrations/slack/home_org_repair.go:83` (`repairTeamHomeOrg`, added by #1134, runs at every boot) re-points an existing home org to the oldest connection's org, under its duplicate-shape guards.
- Pre-existing in released versions: `GetConnectionByTeamID` (`service.go:341`) routes inbound traffic of a workspace with no home org to the oldest connection for the team, which can be a forged one.

The token capture and admission path is on main only (not in v0.60.0); the routing fallback dates back to 35f3aa23.

## Proposal

1. `server/internal/handlers/integrations/service.go` `applyUpdateSettings`: for `models.ConnectionTypeSlack`, restore the server-owned keys from the stored settings after `credentials.MergePatch`, like `restoreMSTeamsBotServerFields` does for the Teams bot (a `restoreSlackServerFields(existing, merged)` next to it). Keys: `team_id`, `team_name`, `bot_user_id`, `installed_by_user_id`, `scopes`. A key absent from storage stays absent (a PATCH cannot add it either). Operator choices (`mention_on_call`, `comment_ingestion`, default channel...) stay editable. Check the Slack settings model (`models.SlackSettings`) for any other key only the install writes, and include it.
2. Do not let a connection's `team_id` alone pick an org for a workspace that has no home org:
   - `findOrCreateOrganizationByTeamID` (`integrations/slack/service.go:979`): only reuse an org whose connection for the team was written by an OAuth exchange. Recommended: verify the candidate connection's stored bot token with Slack `auth.test` and require the returned `team_id` to match before reusing its org (a forged row holds the attacker's own workspace token, so it fails). If the check fails or errors, fall through to creating a new org as before #1134.
   - `repairTeamHomeOrg` (`home_org_repair.go:83`): apply the same verification to `oldestConn` before moving the home org; skip the team (log) when it does not hold.
   - `GetConnectionByTeamID` fallback (`service.go:361`): step 1 closes new forgeries. Rows already forged on a deployment are not detectable without the token check; apply the same `auth.test` match in the fallback only if it can be cached cheaply (inbound handlers call it on every request), otherwise leave it and rely on step 1 plus the migration below.
3. Optional, recommended: a boot-time sweep (like `ReportSplitHomeOrgRepair`) that logs Slack connections whose `team_id` differs from the `auth.test` team of their own token, so an operator can find rows forged before the fix. Logging only, nothing deleted.

## Tests

- `server/internal/handlers/integrations`: PATCH of a Slack connection carrying a different `team_id`, `team_name`, `bot_user_id`, `installed_by_user_id` and `scopes` leaves every one of them unchanged in storage. Fails before the fix. Positive control: the same PATCH also flips `mention_on_call`, and that change is stored.
- `server/internal/integrations/slack`: public install of team T while another org holds a connection whose `team_id` is T but whose token belongs to another team (fake Slack server answering `auth.test` with that other team): the install creates a new org (or uses the real home org), writes the bot token there, and records no home org pointing at the forging org. Positive control: a connection whose token's `auth.test` team is T is still reused (the #1134 behaviour for genuine org-scoped installs).
- Same two cases for `RepairSplitHomeOrgs`: a forged oldest connection does not attract the home org; a genuine one still does.

## To verify

- Whether any other code path writes a Slack connection's settings from user input (MCP integration tools, import/export of integrations): each must keep the server-owned keys too.
- That the dashboard's Slack integration edit page never sends `team_id` and friends back in its PATCH (if it does, the restore makes them no-ops, which is fine).
