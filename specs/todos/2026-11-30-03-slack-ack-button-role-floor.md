---
model: opus     # authorization of a chat-ops write
effort: medium
---

# The Slack Acknowledge button acks for any workspace user, with no SolidPing membership or role

## Problem

Found by the security scan of 2026-11-30 (finding BB2). Severity: Low. Who can trigger it: anyone in the Slack
workspace connected to the org who can see a channel the alerts post to. That includes workspace members and
guests with no SolidPing account, members whose SolidPing membership was removed, and `viewer` members.

#1121 (spec `specs/done/2026/11/2026-11-29-04-slack-interactive-incident-lifecycle.md`) set the rule for Slack
chat-ops: "every Slack action must act as the linked SolidPing user with that user's role, not as the bot". Its
new actions follow it. `slackWriter` (`server/internal/integrations/slack/lifecycle.go:91-124`) maps the Slack
user with `identitylink.SlackUserToMember` and refuses unlinked users, non-members and read-only roles, and the
service checks again with `requireChatWriter` (`server/internal/handlers/incidents/service.go:3339-3358`).

The Acknowledge button on the same alert message was left as it was:

- `handleAcknowledgeIncident` (`server/internal/integrations/slack/interactions.go:260-300`) resolves the org
  from `team_id` and calls `AcknowledgeIncidentFromSlack` with the raw Slack user id and name.
- `AcknowledgeIncidentFromSlack` (`service.go:3287-3297`) acknowledges with no `ActorUID` and no
  `requireChatWriter`.
- The Telegram variant (`service.go:3319-3332`) does call `requireChatWriter`, since finding AP1 (2026-11-17,
  #914). The REST ack route requires `RequireOrgWrite` (`server/internal/app/server.go:1621`).

Acknowledging cancels the pending escalation steps. So someone who cannot resolve the incident from Slack, and
could not ack it in the dashboard, can stop the on-call person from being paged for it. The message then shows
the clicker's Slack name, and the event has no SolidPing actor.

Earlier scans (2026-11-07, 2026-11-10) accepted "workspace members can ack" as the Slack trust model. #1121 now
states the opposite rule for Slack actions and enforces it on the Resolve button sitting next to Acknowledge, so
the two buttons disagree. That is why this is filed now.

Out of scope: "I'm unavailable" and "Escalate" (`interactions.go:386-404`, `:405-465`) only log and reply
ephemerally, with no state change. Thread replies synced as comments (`events.go:449`) and `/solidping comment`
(`comment_command.go:71`) only append to the timeline. See Open questions.

## Proposal

1. `handleAcknowledgeIncident` (`interactions.go:260`): call `h.slackWriter(ctx, interaction.Team.ID,
   interaction.User.ID, interaction.User.Username)` first. Return its refusal (ephemeral, with the
   Account → Notifications linking hint) when it refuses, and leave the message untouched.
2. Pass the resolved `actor.UserUID` to `AcknowledgeIncidentFromSlack` (`service.go:3287`), and have it call
   `requireChatWriter` before acknowledging, as the Telegram variant does (`service.go:3319-3332`). Set
   `ActorUID` on the `AcknowledgeIncidentRequest` so the event and `AcknowledgedBy` name the SolidPing user.
   Keep the Slack id, name and team on the payload, as today.
3. Update the `IncidentService` interface in `server/internal/integrations/slack/service.go` and its test fakes.
4. Docs: say in `web/docs/docs/configuration/notifications.md` (Slack section) that the Acknowledge button
   needs a linked SolidPing account with the `user` role, like Resolve, Update and Declare.

## Tests

- `server/internal/integrations/slack/` ack tests: an ack click from a Slack user linked to nobody is refused
  with the ephemeral linking message. The incident stays unacknowledged and its escalation jobs stay queued.
  Fails before the fix.
- Same for a linked `viewer` member (refused, read-only message), and for a user whose membership was removed.
- `server/internal/handlers/incidents/` service test: `AcknowledgeIncidentFromSlack` with an empty or
  non-member `ActorUID` returns `ErrNotOrgMember` and changes nothing.
- Positive control: a linked member with the `user` role acknowledges from the button. The incident is
  acknowledged, escalation is cancelled, the event carries the SolidPing actor plus the Slack id, and the
  channel message is rewritten as today.

## Open questions

- Should the floor also apply to the Discord and Mattermost Acknowledge buttons
  (`service.go:3465`, `:3485`)? Mattermost has no account mapping today, so it would need one first.
  Recommended: no, keep this spec to Slack, where the identity link exists. File the other two separately if
  wanted.
- Should Slack thread replies and `/solidping comment` from unlinked users still become incident comments?
  Recommended: yes, keep them. They only add to the timeline, and the thread sync is meant to mirror the
  conversation.

## Resolved open questions

- Discord and Mattermost Acknowledge buttons: out of scope. Keep this spec to Slack, where the identity link
  exists; the other two are filed separately if wanted. (autopilot: recommended answer)
- Slack thread replies and `/solidping comment` from unlinked users keep becoming incident comments: they only
  add to the timeline, and the thread sync mirrors the conversation. (autopilot: recommended answer)
