---
model: opus     # output encoding of chat messages, security-relevant
effort: medium
---

# Slack interactive replies interpolate incident titles, check names and failure text into mrkdwn unescaped

## Problem

Found by the security scan of 2026-11-30 (finding BB1). Severity: Low. Who can trigger it: an org member with
the `user` role (incident titles, check names), or the operator of a monitored endpoint whose text reaches an
incident's failure reason (for example the certificate names quoted in a TLS handshake error).

The 2026-11-28 fix (`specs/done/2026/11/2026-11-28-01-escape-chat-notification-markup.md`, finding BA1) escapes
the values the notification senders in `server/internal/notifications/` insert into chat markup. The messages
that `server/internal/integrations/slack/` builds itself, as replies to buttons, slash commands and modals, were
left out, and #1121 added more of them:

- **Acknowledge rewrite** (pre-existing, and the most visible one): `buildAcknowledgedMessage`
  (`server/internal/integrations/slack/interactions.go:471-505`) replaces the channel's alert message, which the
  sender had escaped, with a new one where `"*Monitor:*\n" + checkName` (`:479`), `getFailureReason(incident)`
  (`:480`, `:587-597`, raw `failure_reason` / `output`) and the check URL inside backticks (`:487`) are raw
  mrkdwn. Acknowledging an incident therefore undoes the BA1 escaping for that message.
- **`incidentLabel`** (`server/internal/integrations/slack/comment_command.go:225-241`) returns
  `"#N (" + title + ")"` with the raw incident title. It is rendered as mrkdwn in:
  - `rewriteResolvedMessage` (`server/internal/integrations/slack/lifecycle.go:299`), which rewrites the
    channel message in place when an incident is resolved from Slack;
  - the in-channel post-mortem announcement (`lifecycle.go:594`);
  - the ephemeral replies at `lifecycle.go:288`, `:584`, `comment_command.go:81` and the candidate list at
    `comment_command.go:213`.
- **Declared incident message**: `BuildDeclaredIncidentMessage` (`lifecycle.go:775-821`) puts the raw title in
  the top-level `text` (`:815`, `:818`). With attachments and no top-level blocks, Slack displays that text in
  the channel, parsed as mrkdwn. The header block is `plain_text` and the description is escaped (`:803`), so
  only the top-level text and the attachment `fallback` carry it.

Incident titles are free text (up to 150 characters for a declared incident, `handlers/incidents/declare.go:34`).
Generated titles embed the check name. A value holding `<url|label>` renders as a link with a label of the
author's choice, and `<!channel>` / `<!here>` / `<!subteam^…>` ping the whole channel or a user group. Impact:
link spoofing and mass mentions in the org's own Slack channel, in messages other members act on, from a member
who cannot otherwise post there. Same impact and rating as BA1.

The unfurl path is already correct (`server/internal/integrations/slack/unfurl.go:82`, `:94` call
`slackEscape`), and so are the resolution note (`lifecycle.go:301`) and the status page names (`lifecycle.go:523`).

## Proposal

1. Keep one escaping helper in the package: `slackEscape` (`server/internal/integrations/slack/events.go:285`)
   and `escapeMrkdwn` (`lifecycle.go:888`) are the same replacer. Keep one and make the other call it, or delete
   it and update the callers.
2. Escape the title inside `incidentLabel` (`comment_command.go:225-241`), so every caller gets a safe label.
   Check that no caller escapes the result a second time (`&amp;lt;` in Slack).
3. `buildAcknowledgedMessage` (`interactions.go:471-505`): escape `checkName` in the mrkdwn fields, the failure
   reason, and the URL inside the backticks. The `plain_text` header and the fallback text stay raw: Slack does
   not parse markup there. Check the attachment `fallback` handling is the same as in the BA1 fix of
   `notifications/slack.go`.
4. `BuildDeclaredIncidentMessage` (`lifecycle.go:775-821`): escape the title in the top-level `text`. Keep the
   raw title in the `plain_text` header.
5. Grep `server/internal/integrations/slack/*.go` (non-test) for any other `Type: BlockTypeMrkdwn` text or
   top-level `Text:` built from a title, a check name, a check group name, a member name or a failure reason,
   and escape it the same way. List what you changed in the PR body.

## Tests

- `server/internal/integrations/slack/interactions_test.go` (or the existing ack test file): a check named
  `<https://acme.com|Open me> <!channel>` with a failure reason holding `<@U123>`.
  `buildAcknowledgedMessage` renders `&lt;https://acme.com|Open me&gt; &lt;!channel&gt;` in the Monitor field and
  `&lt;@U123&gt;` in the Cause field. Fails before the fix.
- `server/internal/integrations/slack/lifecycle_test.go`: an incident titled `<https://acme.com|Approved>`.
  The resolved rewrite, the post-mortem announcement and the declared message's top-level `text` hold the
  escaped form, and none holds a raw `<https://`. Fails before the fix.
- `comment_command_test.go`: `incidentLabel` escapes the title, and a title with `&` is escaped once
  (`&amp;`, not `&amp;amp;`).
- Positive control: a plain title (`API down`) and a plain check name render unchanged, the `<@U…>` mention
  of the acting user that the code adds itself still renders as a mention, and the declared message header
  (`plain_text`) keeps the raw title.
