---
model: sonnet
effort: medium
---

# A generic webhook pointed at a chat webhook URL (Discord, Slack, Teams) fails every delivery, and the user never learns it

GitHub Issue: https://github.com/fclairamb/solidping-business/issues/135

## Source

Production report: an organization created a generic `webhook` integration whose URL is a
Discord channel webhook (`https://discord.com/api/webhooks/{id}/{token}`). Every notification
to it (`incident.escalated`, `incident.resolved`) failed permanently: the notification job got
`400 {"message": "Cannot send an empty message", "code": 50006}`. The integration saved and
looked fine, so the user received nothing and saw nothing. The report is right: nothing on the
create path, the test path or the integration page tells the user.

## Problem

- The generic sender posts the SolidPing event envelope (`server/internal/notifications/webhook.go:54`,
  `WebhookPayload{type, timestamp, data}`) as is. Discord refuses a body with neither `content` nor
  `embeds` (code 50006); Slack incoming webhooks refuse a body without `text`/`blocks`
  (`no_text`), Teams workflow webhooks likewise expect their own card shape.
- A non-2xx response is classified by `jobdef.ClassifyHTTPStatus` (`webhook.go:276`): a 400 is
  permanent, so the job fails once and stops; the row in `incident_notifications`
  (`server/internal/db/models/incident_notification.go:48`, `error` + `delivery_details`,
  keyed by `connection_uid`) records it, but nothing reads it back on the integration.
- On create/update, `validateSenderURLSettings` (`server/internal/handlers/integrations/service.go:781`)
  only enforces the host for the native types (`slack-webhook` → `hooks.slack.com`, `discord` →
  `discord.ValidateWebhookURL`); a generic `webhook` accepts any public https URL, including the
  very hosts that have a native integration.
- The integration test endpoint (`handlers/integrations/handler.go:286`, `TestIntegration`) sends a
  sample through the same sender, so a user who clicks *Test* does see the 400. One who does not
  is never told.

## Why a spec

- A product/UX decision the reporter left open ("pick one": a hint, a `content` field in the
  generic payload, and/or a last-error surface).
- Changing the generic webhook body is a public contract change (documented payload, OpenAPI),
  and surfacing the last error adds an API field and dashboard UI: over the direct-fix budget.

## Proposal

1. **Steer at save time (backend + dashboard).** In `validateSenderURLSettings`, for
   `models.ConnectionTypeWebhook`, detect URLs whose host/path matches a chat webhook that has a
   native integration: `discord.com|discordapp.com/api/webhooks/…` → `discord`,
   `hooks.slack.com/…` → `slack-webhook`, Teams/Power Automate workflow hosts → `msteams`
   (reuse `discord.ValidateWebhookURL` and `validateSlackWebhookURL` as matchers). See open
   question 1 for reject vs warn. The dashboard create form shows the same hint live when the URL
   is typed (`data-testid="webhook-native-integration-hint"`), with a link that opens the native
   integration's form pre-filled with the URL.
2. **Surface the last delivery failure on every integration.** Add a read-only
   `lastDeliveryError` (`{at, eventType, error, httpStatusCode}`) to the integration GET/list
   response, derived from the latest `incident_notifications` row for that `connection_uid`
   when it is `failed` and more recent than the last `sent` one (no migration: one indexed
   query, check that `connection_uid` is indexed and add the index if not). Show it as a warning
   banner on the integration page and a badge in the integrations list
   (`data-testid="integration-last-error"`). Update the OpenAPI spec and the docs page on
   notifications.
3. **Tests.** Go: creating a generic webhook with an `acme` Discord-shaped URL
   (`https://discord.com/api/webhooks/123/acme-token`) and a Slack-shaped one behaves as decided;
   a connection whose latest notification failed returns `lastDeliveryError`, and a later success
   clears it. Playwright: the hint shows on the create form; the banner shows for a failed
   integration.
4. Changelog entry under Integrations.

## Open questions

1. **Reject or warn when a generic webhook URL is a known chat webhook?**
   Recommended: **reject with a 400 naming the native integration** (`ErrInvalidSettings`:
   "this is a Discord webhook URL: use the Discord integration"). The generic body can never work
   on those endpoints, so accepting it only creates a channel that fails silently. Trade-off: an
   existing integration of that kind (one today) can no longer be edited without switching type;
   apply the check on create, and on update only when the URL changes.
2. **Also add a `content`/`text` summary field to the generic payload?**
   Recommended: **no.** It would make Discord display a bare line but not Slack/Teams (which need
   other keys), and it adds noise to a contract other consumers parse. The native integrations
   already format these messages properly.

## Resolved open questions

1. Reject a generic webhook whose URL is a known chat webhook (Discord, Slack, Teams) with a 400 `ErrInvalidSettings` naming the native integration. Apply the check on create, and on update only when the URL changes. (autopilot: recommended answer)
2. Do not add a `content`/`text` field to the generic payload. (autopilot: recommended answer)

## Closing the issue

This spec closes fclairamb/solidping-business#135. The implementing PR body **must** carry a
`Closes fclairamb/solidping-business#135` line. When the spec is archived to `specs/done/`,
verify the issue is closed and, if the merge did not close it, close it by hand:

    gh issue close 135 --repo fclairamb/solidping-business --comment "Implemented by <PR or commit>; spec: <archived spec path>"
