---
model: opus
effort: medium
---

# Chat webhook URLs, which are bearer credentials, are readable by every org member, viewers included

## Problem

Found by the security scan of 2026-12-18 (finding N2).

Severity: Medium. Who can trigger it: any member of the organization, `viewer` included, and any PAT of such a member. No admin right is needed.

- A Slack incoming webhook, a Discord webhook, a Google Chat space URL (`?key=…&token=…`), a Mattermost `/hooks/<token>` URL and a Teams Workflow URL are credentials: whoever holds the URL can post into the channel, with no other secret.
- They are stored in the public `settings` JSON on purpose (`server/internal/crypto/credentials/conn_secrets.go:20-26`). That choice is about encryption at rest ("the threat model (DB-theft only)"), and it is fine for that purpose. But the same choice also decides who can read them over the API:
  - `toResponse(conn, true)` copies every non-secret key of `settings` into the response (`server/internal/handlers/integrations/service.go:335-364`). `GetIntegration` returns it (`service.go:455-481`).
  - `GET /orgs/:org/integrations/:uid` is on `orgGroup` (`server/internal/app/server.go:2179-2181`). `RequireOrgWrite` lets every safe method through for any member (`server/internal/middleware/auth.go:916-927`), so a viewer gets the full `webhook_url`.
  - The generic `webhook` type is exposed the same way: its `url` (which can carry a token in its path or query) and its plain `headers` map.
- The writes have been admin-only since GHSA-jccr-gw48-wq9m (`server.go:2183-2196`). The reads were left open to every member.
- A second path gives the same URL back after a failed delivery:
  - The senders wrap the `http.Client.Do` error (`server/internal/notifications/slackwebhook.go:66-68`, the same in `discord_webhook.go` and `webhook.go`). Go's `*url.Error` text contains the full request URL.
  - `job_notification.go:504-513` stores `err.Error()` on the incident notification row.
  - It is read back by `LastDeliveryError` in `GET /integrations/:uid` (`server/internal/handlers/integrations/chat_webhook_url.go:80-95`). It is also returned by `GET /orgs/:org/incidents/:uid/notifications` and `GET /orgs/:org/notifications` (`server.go:1750-1759`, `incidentnotifications/service.go:54,248`), which are open to every member too.
- Impact:
  - A member, or a read-only stakeholder, copies the URL and posts whatever they want into the team's alert channel, outside SolidPing and outside its audit trail. For example, a fake "resolved" message during a real outage, or a phishing link that the team trusts because it comes from the monitoring bot.
  - The URL keeps working after the member is removed, until someone rotates the webhook at the vendor.
- The MCP `list_integrations` tool does not return settings (`server/internal/mcp/tools_integrations.go:10-13`), so it is not affected.

## Proposal

1. Add one table of the URL-credential keys per integration type, next to `connectionSecretFields`, in `server/internal/crypto/credentials/conn_secrets.go`. It covers:
   - `webhook_url` for `discord`, `googlechat`, `mattermost`, `msteams` and `slack-webhook`;
   - `url` and the values of `headers` for `webhook`.

   These keys stay stored in plain text at rest. Only their API exposure changes.
2. In the integrations service (`toResponse` and its callers in `service.go`), mask these keys when the caller's **live** role is below `admin`:
   - Read the role from the membership row, not from `claims.Role`, which goes stale after a demotion (the M8 class).
   - A URL keeps its scheme and host, and the rest becomes `…` (for example `https://hooks.slack.com/…`). A header keeps its name, and its value becomes `…`.
   - Admins and super admins keep the full value, because the edit form needs it.
   - Add a boolean such as `"masked": true` to the response, so dash0 can show the value as hidden instead of as an editable string.
3. Strip the URL from delivery errors before they are stored. In `server/internal/jobs/jobtypes/job_notification.go:504-513`, or in one helper that every sender calls, turn a `*url.Error` into `"<Op> <scheme>://<host>/…: <inner error>"`. This covers new rows. Old rows can keep their text: they expire with the notification history, and the fix in step 2 makes the same URL readable only by admins anyway.
4. dash0: the integration detail and edit pages show the masked value as read-only text for non-admins. They already cannot save it.
5. Docs: `web/docs/docs/` integrations page, one sentence saying that webhook URLs are visible to admins only (since the release that ships this).

## Tests

- `server/internal/handlers/integrations/service_test.go` (or the handler test), a table over the five chat types plus `webhook`:
  - **Fails before the fix:** a `viewer` and a `user` `GET /integrations/:uid` and receive a `webhook_url` / `url` / `headers` value that is not the stored one, and that contains no path or query.
  - **Positive control:** an `admin` receives the exact stored URL and headers.
  - A member demoted from admin to `user` gets the masked value on their next request, with the same token.
- `server/internal/jobs/jobtypes/job_notification_test.go`: a sender that returns a `*url.Error` for `https://hooks.slack.com/services/T0/B0/secret`. The stored notification error does not contain `secret` and does contain `hooks.slack.com`. Positive control: an error with no URL (for example a 400 with a body snippet) is stored unchanged.
- `server/internal/handlers/incidentnotifications`: `GET /notifications` returns the stripped error.

## To verify

- How the integrations service reads the caller's live role: reuse what `RequireOrgAdmin` reads (`middleware/auth.go`), or `members.Caller` (`members/service.go:105-113`).
- Whether any other response type embeds integration settings: escalation policy targets, the notification-routing views, manifest export (`GET /orgs/:org/apply` export) and the check export. An export by an admin may keep the full value.
- Whether `zulip.site_url` and `ntfy`/`gotify` server URLs can carry a token. If they can, add them to the table.
