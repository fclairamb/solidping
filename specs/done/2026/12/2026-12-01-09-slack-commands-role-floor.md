---
model: opus
effort: medium
---

# Slack mention and `/solidping` commands that change checks or the integration need a linked member with the `user` role

## Problem

Found by the security scan of 2026-12-01 (finding BC4).

Severity: Medium. Who can trigger it: any member of the Slack workspace the org connected, guests included, with no SolidPing account at all, in any channel or DM where the bot is present.

- `server/internal/integrations/slack/events.go:78` (`handleAppMention`) hands every `@solidping …` mention to `handleMentionCommand` (`mention_commands.go:34`) with no check on who sent it.
- `mention_commands.go:190` (`handleChecksRemove`) resolves the org from the team ID only and calls `checksService.DeleteCheck`: a workspace guest can delete the org's monitoring checks.
- `mention_commands.go:68` (`handleChecksAdd`, also reached by `/solidping create`, `solidping_command.go:152`) and `/solidping check <url>` (`solidping_command.go:63` → `commands.go:68`, `CreateCheck` at `commands.go:165`) create checks in the org (quota, and probes from the org's regions).
- `mention_commands.go:458` (`handleConfigDefaultChannel`) rewires the integration's default notification channel.

#1121 and #1136 (BB2) put the incident lifecycle (declare, resolve, update, postmortem, acknowledge) behind `slackWriter` (`lifecycle.go:91`: linked identity, joined member, `user` role) and the service-side `requireChatWriter`. Check deletion and creation and integration configuration are more privileged than acknowledging, and still accept any workspace member. Telegram got the equivalent floor in AP1.

## Proposal

1. `server/internal/integrations/slack/mention_commands.go`: gate `checks add`, `checks rm`, and `config default-channel` on `h.slackWriter(ctx, event.TeamID, event.User, …)` before doing anything, replying with its ephemeral refusal (sent as a mention error) when it refuses. `config default-channel` changes the org's integration: require `admin` there (check what the dashboard requires to edit an integration and use the same floor).
2. `server/internal/integrations/slack/commands.go` `handleCheckCommand` (the `/solidping check` path): same gate, returning `slackWriter`'s ephemeral response.
3. Service side, as for the lifecycle: make the check creation/deletion helpers the Slack paths call (`Service.CreateCheckWithOptions`, `Service.CreateCheck`, the `DeleteCheck` call) take the resolved actor and refuse without a writer, so a future entry point cannot skip the gate.
4. Read-only commands (`checks list`, `results`, `incidents list`, `help`) keep their current behaviour (see Open questions).

## Tests

- `integrations/slack`: `@solidping checks rm <slug>` from an unlinked Slack user, from a linked viewer and from a linked user who left the org leaves the check in place and replies with the refusal; fails before the fix. Positive control: a linked `user`-role member removes it.
- Same matrix for `checks add`, `/solidping check <url>`, `/solidping create` and `config default-channel` (admin floor for the last one).
- `checks list` from an unlinked user still answers (documents the read decision).

## Resolved open questions

- Read commands (`checks list`, `results`, `incidents list`) do not require a linked member for now: they show what the org already posts into that workspace. Revisit with the comment-ingestion decision of BB2. (autopilot: recommended answer)

### Original question

- Should read commands (`checks list`, `results`, `incidents list`) also require a linked member? Recommended: no for now, they show what the org already posts into that workspace; revisit with the comment-ingestion decision of BB2.
