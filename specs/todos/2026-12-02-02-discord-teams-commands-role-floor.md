---
model: opus
effort: high
---

# Discord and Microsoft Teams chat commands create and delete checks for anyone in the guild or tenant

## Problem

Found by the security scan of 2026-12-02 (finding BD2).

Severity: Medium. Who can trigger it: any member of the Discord server (guild) connected to an org, guests included, through a slash command or an `@SolidPing` mention. For Teams, anyone in the linked Microsoft 365 tenant who can message the bot in a team or chat where it is installed. None of them needs a SolidPing account.

This is the Discord and Teams side of the Slack finding BC4, fixed for Slack only in d9cb9f9c (#1163). That commit lists these two command paths as follow-ups.

Discord (`server/internal/integrations/discord/commands.go`):
- `DispatchCommand` (`:66`) runs every command with no check on the actor. It is reached from slash commands (`interactions.go:459`) and from any human mention in the guild (`gateway_messages.go:102`).
- `checksAdd` (`:131`, also the `check` shorthand) creates a check through `Service.CreateCheck` (`service.go:900`). That uses up the org's check quota and points probes at a target the caller chooses.
- `checksRemove` (`:220`) calls `checks.Service.DeleteCheck` (`server/internal/handlers/checks/service.go:2977`), which checks no role of its own: the HTTP middleware is the only floor, and the chat path skips it.
- `configDefaultChannel` (`:323`) rewires where the org's incident notifications go.

Microsoft Teams (`server/internal/integrations/msteams/mention_commands.go`):
- `handleMentionCommand` (`:45`) has the same shape. `handleChecksAdd` (`:81`, `CreateCheckWithOptions` at `:95`), `handleChecksRemove` (`:166`, `DeleteCheck` at `:178`) and `handleConfigDefaultChannel` (`:387`) run for any sender.

Impact: an outsider in a large community Discord or in the company tenant can delete production checks (their incident history goes with them), flood check creation, or redirect notifications. The org's role model does not apply. Slack now requires a linked member with the `user` role (`admin` for config): `slackMember`, `server/internal/integrations/slack/lifecycle.go:103`.

## Proposal

1. Discord: add `identitylink.DiscordUserToMember(ctx, db, conn, discordUserID)` (`server/internal/identitylink/discord.go`), modelled on `SlackUserToMember` (`slack.go:245`). Only trust a verified link: a Discord sign-in provider row, or a `discord` contact verified by the user. A typed contact value alone is not a link (see BC3).
2. Discord: in `DispatchCommand`, put `checks add`, `check`, `checks rm` and `comment` behind a joined member with at least `user`, and `config default-channel` behind `admin`, reusing the Slack refusal texts. Keep `checks list`, `incidents` and `help` open as they are.
3. Teams: same gates in `handleMentionCommand`. Teams has no per-user link today. Until it has one, refuse the mutating subcommands with an ephemeral reply that points to the dashboard (see Open questions). `link` keeps its own one-time-code check.
4. Defence in depth: give the chat-originated create and delete paths an explicit actor (`ChatActor` + user UID) and check the role in the service, like `requireChatWriter` (`server/internal/handlers/incidents/service.go:3357`). A future transport then cannot skip the floor.
5. Audit-log each chat-originated check creation, deletion and channel change with the chat user ID and the resolved SolidPing user.

## Tests

- `server/internal/integrations/discord`: `checks rm <slug>` from a guild user with no linked member is refused and the check still exists. Fails before the fix (the check is deleted). Positive control: the same command from a linked `user`-role member deletes it.
- Same package: `checks add` from a linked `viewer` member is refused and creates no check. `config default-channel` from a linked `user` member is refused; from an `admin` it applies.
- Same package: `checks list` from an unlinked guild user still answers (positive control for read-only commands).
- `server/internal/integrations/msteams`: `checks rm` and `config default-channel` from any tenant user are refused and change nothing. Fails before the fix. `checks list` and `link <code>` still work.

## Open questions

- Teams has no mapping from a Microsoft 365 user to a SolidPing member. Should the mutating Teams commands be refused until one exists, or mapped through a Microsoft sign-in provider (tenant + object ID) when the org uses one? Recommended: refuse them now with a pointer to the dashboard, and map through the Microsoft sign-in provider in a later spec.

## Resolved open questions

- Teams user mapping: refuse the mutating Teams commands (`checks add/rm`, `config default-channel`) now, with a pointer to the dashboard; mapping through the Microsoft sign-in provider (tenant + object ID) is left to a later spec. (autopilot: recommended answer)
