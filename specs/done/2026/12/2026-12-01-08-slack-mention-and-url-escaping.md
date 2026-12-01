---
model: opus
effort: medium
---

# Escape the on-call mention line and the `checks add` reply link in chat messages

## Problem

Found by the security scan of 2026-12-01 (finding BC3).

Severity: Low. Who can trigger it: a `user`-role member of the org who is (or puts themselves) on call, for the mention line; any Slack workspace member who can mention the bot, for the `checks add` reply. Both are gaps left by the BA1 (#1093) and BB1 (#1136) escaping fixes.

1. On-call mention line of incident alerts:
   - `server/internal/handlers/usernotifications/service.go:587` (`newContact`) validates WhatsApp and email contact values but stores a `slack_user` contact `Value` as given, with no format check.
   - `server/internal/identitylink/slack.go:91` (`contactIdentity`) returns that value as the Slack identity (verification is not required).
   - `server/internal/notifications/slack.go:437` (`renderMentions`) emits `"<@" + ExternalID + ">"` raw, and the fallback `DisplayName` (the member's self-chosen `user.Name`, `jobs/jobtypes/mentions.go:350`) raw, into a mrkdwn context block. A value carrying `>`, `<!channel>`, `<!here>` or a `<url|text>` link renders as a broadcast ping or a spoofed link inside an alert posted by SolidPing.
   - `server/internal/notifications/discord.go:474` (`renderDiscordMentions`) has the same raw `DisplayName` fallback (Discord's allowed-mentions list blocks foreign pings, but markdown links render), and an invalid ID in the allowlist makes Discord refuse the whole notification.
2. `server/internal/integrations/slack/mention_commands.go:107` (`handleChecksAdd`) formats the raw URL argument into `<%s|%s>`; only the label is escaped. `checkhttp` validation (`checkers/checkhttp/config/validate.go:28`) is a scheme prefix plus `url.Parse`, which accepts `|` and `>` in the path, so the bot's own reply can carry attacker-chosen mrkdwn.

## Proposal

1. `server/internal/handlers/usernotifications/service.go` `newContact`: refuse a `slack_user` value that is not a Slack user ID (`^[UW][A-Z0-9]{2,}$`, check the exact shape against Slack's docs and the IDs the suggestion builder produces) with a validation error, like WhatsApp and email. Discord contacts are already not creatable directly: confirm and leave them.
2. `server/internal/notifications/slack.go` `renderMentions` and `discord.go` `renderDiscordMentions`: emit `<@id>` only when the ID matches the provider's format (otherwise fall back to the name), and pass the `DisplayName` fallback through the existing escaping helpers of `notifications/markup_escape.go`. Keep the Discord `ids` allowlist limited to well-formed IDs.
3. `server/internal/integrations/slack/mention_commands.go:107`: build the link with the shared helper that escapes both halves (`slackLink` in `notifications/slack.go`, or an equivalent in the integration package), and escape the slug in backticks too.
4. Grep the Slack, Discord, Mattermost, Teams, Google Chat and Zulip senders for any other `<…|…>` or mention built from stored values, and fix them the same way.

## Tests

- `usernotifications`: creating a `slack_user` contact with a value containing `>` or `<!channel>` is refused; fails before the fix. Positive control: a well-formed `U…` ID is accepted.
- `notifications`: `renderMentions` with a target whose `ExternalID` is malformed and one whose `DisplayName` contains `<!here>` produces no `<!` sequence and no extra link; a well-formed ID still renders `<@U…>` (positive control). Same for `renderDiscordMentions` with a markdown link in the name.
- `integrations/slack`: `checks add` with a URL containing `|` and `>` replies with a message whose mrkdwn contains a single link to the escaped URL; a plain URL renders as before (positive control).
