---
model: opus
effort: medium
---

# The Discord Acknowledge button acks an incident for anyone in the guild

## Problem

Found by the security scan of 2026-12-03 (finding BE1).

Severity: Low. Who can trigger it: any member of the Discord server (guild) connected to an org, guests included, with no SolidPing account. In a DM, a viewer of the org whose Discord account is a verified contact.

The Slack Acknowledge button got a member and role floor in BB2 (`2026-11-30-03-slack-ack-button-role-floor`). That spec left the Discord and Mattermost buttons out of scope because Discord had no identity link then. #1178 (BD2) has since added one (`identitylink.DiscordUserToMember`, `server/internal/identitylink/discord.go:133`) and gated the Discord commands with it. The Acknowledge button still goes around it:

- `dispatchComponent` (`server/internal/integrations/discord/interactions.go:237`) calls `acknowledgeFromInteraction` (`:266`) for every press.
- `ackOrgUID` (`:349`): in a guild, it returns the connection's org without looking at the presser. In a DM, it requires a verified `discord` contact in the incident's org, but checks no role.
- `AcknowledgeIncidentFromDiscord` (`server/internal/handlers/incidents/service.go:3485`) passes only the Discord id and name. `AcknowledgedBy` stays empty and `requireChatWriter` (`:3359`) is never called. Slack (`:3302`) and Telegram (`:3339`) both call it.

Impact: anyone who can see the alert channel can ack an incident. That cancels the escalation policy, so on-call is never paged. The ack is visible in the channel and does not cross org boundaries, which is why this is Low (the same rating as BB2). The commands and the button sent with the same alert now disagree: `comment` needs a linked `user` member, but the ack button needs nothing.

## Proposal

1. In `acknowledgeFromInteraction`, resolve the presser before acking: `identitylink.DiscordUserToMember` for the org that `ackOrgUID` returned, then `requireChatMember(..., models.MemberRoleUser)` (`server/internal/integrations/discord/chat_member.go:31`). Use the guild path and the DM path alike. Reuse the Discord command refusal texts (`chatMember`, `chat_member.go:139`) as an ephemeral reply. A refused press must not rewrite the message or clear its buttons.
2. Give `AcknowledgeIncidentFromDiscord` a `models.ChatActor` (or a user UID) as the Slack variant has. Call `requireChatWriter` in the service, and set `AcknowledgedBy` to the linked user. Keep the Discord id and name on the event payload as the label of who pressed. Update the interface at `server/internal/integrations/discord/service.go:31` and its fakes.
3. Leave `ActionUnavailable` and `ActionEscalate` as they are: they only log and reply.

## Tests

- `server/internal/integrations/discord/interactions_test.go`: an Acknowledge press in a guild from a Discord user with no linked member is refused with an ephemeral reply. The incident stays unacknowledged and its escalation jobs remain. This fails before the fix, because the incident gets acked.
- Same file: a press from a linked member with the `viewer` role is refused.
- Positive control: a press from a linked `user` member acks the incident, with `AcknowledgedBy` set to that user.
- `interactions_dm_test.go`: a DM press from a viewer with a verified contact is refused. The same press from a `user` member still acks (positive control for the DM path).
- `server/internal/handlers/incidents`: `AcknowledgeIncidentFromDiscord` with an empty or non-member actor returns `ErrNotOrgMember` and changes nothing.

## Open questions

- Should the Mattermost Acknowledge button (`AcknowledgeIncidentFromMattermost`, `service.go:3505`) get the same floor? Mattermost has no account mapping, so it would need one first. Recommended: no, keep this spec to Discord, and file Mattermost separately once a mapping exists.

## Resolved open questions

- Mattermost Acknowledge button: out of scope. Keep this spec to Discord; Mattermost gets its own spec once it has an account mapping. (autopilot: recommended answer)
