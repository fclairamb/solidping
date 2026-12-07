---
model: sonnet
effort: medium
---

# Telegram (bring-your-own bot) org channel

## Problem

Chat coverage is Slack, Discord, Teams, Google Chat, Mattermost, Matrix,
Zulip — but no Telegram except the instance-level direct-channel bot
(`telegram` severity token, `jobs/jobtypes/job_escalation_step_telegram.go`),
which pages individual users and requires the operator to host one shared
bot. Uptime-Kuma-style self-hosters expect "paste my BotFather token and my
chat id, get alerts": an org-level, per-org-credentialed channel. Sketch:
[2026-03-22-telegram-notifications.md](../ideas/2026-03-22-telegram-notifications.md).

Naming collision is the design decision: the literal `"telegram"` is already
the synthetic severity token for the per-user direct channel
(`handlers/severities/service.go:57`), and fan-out matches severity tokens
literally against `conn.Type` (`job_escalation_step.go:396`). An org
ConnectionType named `telegram` would fire every member's direct chat on top
of the org channel. The channel type is therefore **`telegram-bot`**, the
same deliberate split as `slack`/`slack-webhook` and `msteams`/`msteams-bot`
(`db/models/integration.go:30-45`).

## Proposal

A `telegram-bot` connection: the org pastes its own BotFather token and a
destination chat id (group, supergroup, channel, or private chat the bot can
message). Optional knobs: forum topic thread id, silent delivery, plain vs
HTML body. One-way (no ack buttons this round — Telegram callback plumbing
belongs to the instance bot path). Server backend + tests + docs only; no
dash0 form (creatable via API and the Terraform provider, which needs only
its doc-comment type-list update).

### Connection settings

| Key | Type | Where | Required | Default | Rules |
|-----|------|-------|----------|---------|-------|
| `bot_token` | string | `settings_sensitive` | yes | — | `^[0-9]+:[A-Za-z0-9_-]{30,}$` |
| `chat_id` | string | `settings` | yes | — | `^(-?[0-9]{1,20}|@[A-Za-z][A-Za-z0-9_]{4,31})$` (numeric id, negative for groups/supergroups, or `@username` for public channels) |
| `thread_id` | int | `settings` | no | 0 | ≥ 0; 0 = no thread (wire-omitted) |
| `format` | string | `settings` | no | `"html"` | enum `html` \| `plain` |
| `silent` | bool | `settings` | no | false | maps to Bot API `disable_notification` |
| `show_context` | bool | `settings` | no | true | `false` drops the Organization / Group / Labels lines and skips their lookup |

`bot_token` is encrypted at rest via `connectionSecretFields` and masked in
GET responses (`handlers/integrations/service.go:322` loops the registry);
everything else stays public so the (future) edit form can render it.

**No create-time API probe.** `getMe` validates the token but not the chat
id; a `sendMessage` probe spams the chat. "Verify before persist"
(`checkCreateTypeConstraints`) exists only for paid/abusable phone APIs
(Twilio, SMS Factor). Invalid credentials surface at send time through the
client's typed errors (`ErrUnauthorized`, `ErrChatNotFound`,
`integrations/telegram/client.go:51-77`) into the audit row and retry chain.

**No URL egress check.** The destination is fixed `api.telegram.org` (or the
instance's `SP_TELEGRAM_BASE_URL` proxy override) — never user-supplied, so
`validateSenderURLSettings` does not apply. The sender reads the base URL
from the instance Telegram config when present, else
`config.DefaultTelegramBaseURL`.

**Client changes (shared with the instance-bot path, backward compatible).**
`integrations/telegram/client.go`:
- `Message.PlainText bool` — true omits `parse_mode` from the wire payload.
  Zero value (false) keeps today's forced `ParseMode: "HTML"`, so every
  existing caller is unchanged by construction.
- `Message.DisableNotification bool` — maps to wire
  `disable_notification,omitempty`; omitted today, omitted for all legacy
  callers.
- Compat test: a zero-value-except-ChatID/HTML `Message` marshals to the
  exact pre-change payload.

HTML mode escapes every interpolated untrusted value (check name, incident
title, org slug) with `telegram.EscapeHTML` — Telegram rejects the entire
message on one bad entity, so a check named `A & B <script>` must not kill
alerting. Plain mode sends the same body without tags and without
`parse_mode`.

Threading: the first alert of an incident is standalone and its message id
is stored (state entry `incidents/<incident>/telegram-bot/<channel>/thread`,
7-day TTL, same window as the instance bot); later events of the incident
reply to it. A resolution never becomes the anchor. A deleted anchor
(`ErrReplyTargetMissing`) is dropped and the alert is re-sent standalone.
The optional `thread_id` is the forum-topic pin, independent of this.
Titles and fields come from the shared chat helpers
(`notifications/chat_fields.go`), also used by Mattermost and Zulip.

Rate limiting: none new. `ErrRateLimited` + `RetryAfter`
(client.go:129) is honored by the retry chain
(`job_notification.go:464` → `jobdef.RetryAfterHint`).
`TelegramRunawayPerHour` stays scoped to the instance-bot path — per-org BYO
bots have their own Telegram quotas.

Sender capabilities: default (comments, acks, reminders notified) — a chat
channel, same as Zulip.

Migrations: none. Settings live in the existing `integrations.settings` /
`settings_sensitive` JSONB columns; no schema-level change.

OpenAPI: no change. `Channel.type` is a free-form string and `settings`
`additionalProperties: true` (`app/openapi/openapi.yaml:16333-16355`); the
type catalog lives in docs, not the schema.

Terraform provider: doc-comment connection-type list only (verified; no
functional change).

### Touchpoints (same checklist as every channel)

- `ConnectionTypeTelegramBot ConnectionType = "telegram-bot"` + entry in
  `AllConnectionTypes()` (completeness test
  `db/models/integration_types_test.go:16`) + explicit
  `case ConnectionTypeTelegramBot` in `CapabilitiesFor`
  (`db/models/integration.go:113`).
- `server/internal/notifications/telegram_bot.go`: sender with
  `telegramBotSettings` struct (snake_case json tags matching the future
  form fields, `//nolint:tagliatelle`); entry in `senderFactories`
  (`notifications/registry.go:114`). The body names the organization, the
  check group and the check's labels before the event fields: a chat alert
  is read on a phone, away from the dashboard's context.
- `server/internal/notifications/sender.go` + `jobs/jobtypes/job_notification.go`:
  `Payload` gains `CheckGroupName`/`CheckGroupSlug`/`CheckLabels`, filled by
  `lookupCheckContext` on the same best-effort terms as the org identity (a
  failed lookup is logged and simply leaves the line out). Additive for every
  sender; only the Telegram one renders them today.
- A "View in SolidPing" link to the incident (or the check) ends the body,
  but only when `SP_SERVER_BASE_URL` can open from another device: empty,
  `localhost`, `*.localhost`, loopback and unspecified addresses get no link,
  so the default `http://localhost:4000` never sends a dead one.
- The group/labels lookup runs only for senders implementing
  `notifications.CheckContextSender` and asking for it on that connection
  (telegram-bot with `show_context` not false): every other channel pays
  no extra query.
- `server/internal/integrations/telegram/client.go`: `Message.PlainText`,
  `Message.DisableNotification`, wire payload.
- `crypto/credentials/conn_secrets.go:27` `connectionSecretFields`:
  `models.ConnectionTypeTelegramBot: {"bot_token"}` (mandatory — without it
  the token sits plaintext in the public settings column and is never
  masked in GETs).
- `handlers/integrations/service.go:591` `validConnectionTypes` +
  `validateConnectionType` branch calling new `validateTelegramBotSettings`
  (chat_id regex, token shape, thread_id ≥ 0, format enum, silent bool).
- `notifications/settings_drift_test.go:42` `senderSettingKeys()` with
  `jsonTagNames(telegramBotSettings{})`; `models.ConnectionTypeTelegramBot`
  added to `mustCover` once the form exists (no
  `formTypesWithoutSenderCheck` entry).
- Docs: Telegram BYO-bot section + table row in
  `web/docs/docs/configuration/notifications.md`; disambiguation
  cross-links both ways with
  `web/docs/docs/configuration/telegram.md` (instance bot).
- dash0: `"telegram-bot"` in `ConnectionType` + `CAPABILITIES` +
  `ALL_TYPES`, icon in `integration-icon.tsx`, per-type panel in
  `integration-form.tsx` (bot_token, chat_id, thread_id, format, silent),
  channel label + form keys in all locale bundles.
- No severity-token, no OpenAPI, no migration, no Terraform functional
  change.

### Test plan

- `notifications/telegram_bot_test.go` (new, httptest, pattern of
  `zulip_test.go`): payload shape — `chat_id` present, `text` contains
  incident title, `parse_mode=HTML` default, no `disable_notification`;
  `format: "plain"` omits `parse_mode`; `silent: true` sets
  `disable_notification: true`; `thread_id: 5` present, `0`/absent omitted;
  HTML escaping (`A & B` → `A &amp; B`); 401/404 responses map to typed
  error classes surfaced as send failure; config errors (missing token /
  chat_id) rejected pre-request.
- `integrations/telegram/client_test.go` (extend): zero-value `Message`
  payload byte-identical to pre-change shape (compat guard);
  `PlainText`/`DisableNotification` round-trips.
- `handlers/integrations/service_telegram_test.go` (new):
  `validConnectionTypes` accepts `telegram-bot`;
  `validateTelegramBotSettings` rejects bad chat_id / token shape / negative
  thread_id / bad format / non-bool silent, accepts the full happy map;
  secret round-trip — `bot_token` lands in `settings_sensitive` encrypted,
  GET response masks it (mirror `matrix_secret_test.go`).
- `notifications/settings_drift_test.go` (extend): entry in
  `senderSettingKeys` derived from `jsonTagNames(telegramBotSettings{})` +
  `formTypesWithoutSenderCheck` exemption.
- `db/models/integration_types_test.go`: passes unmodified once
  `AllConnectionTypes` lists the constant.

## Acceptance Criteria

- [ ] `telegram-bot` constant registered in `AllConnectionTypes`,
      `CapabilitiesFor` (explicit CanNotify case), `validConnectionTypes`,
      `senderFactories`, `connectionSecretFields` (secret: `bot_token`).
- [ ] Sender delivers via the shared `integrations/telegram` client; payload
      carries `chat_id`, optional `thread_id`, `disable_notification`, and
      `parse_mode` only in HTML mode.
- [ ] Client change is backward compatible: legacy `Message` values produce
      the pre-change wire payload (test-asserted).
- [ ] HTML mode escapes all untrusted interpolation via
      `telegram.EscapeHTML` (test-asserted).
- [ ] Create/update validation rejects malformed `chat_id`, `bot_token`,
      negative `thread_id`, bad `format`/`silent` (test-asserted).
- [ ] `bot_token` encrypted at rest and masked in GET responses
      (test-asserted); drift test green with the telegram-bot panel in
      `mustCover`.
- [ ] No URL egress check on this type; no migration; no OpenAPI change.
- [ ] Docs: BYO section + table row in `notifications.md`, disambiguated
      both ways from `telegram.md`.
- [ ] Alert body carries Organization, Group (when grouped) and Labels (when
      labelled), all escaped in HTML mode, and a dashboard link only for a
      public base URL (test-asserted); a failed group/label lookup still delivers.
- [ ] `go test ./...` green in `server/`.
- [ ] dash0: `telegram-bot` creatable from the integrations form
      (type in `ALL_TYPES`, panel writing exactly bot_token, chat_id,
      thread_id, format, silent, show_context; icon and channel label resolve).

## Out of scope

- Two-way interactions (ack buttons, callback plumbing) — instance-bot path
  territory.
- `MarkdownV2` parse mode (HTML + plain cover the ask).
- Per-connection send-rate machinery (typed `RetryAfter` + retry chain
  suffice).
- Any change to the instance-level direct-channel `telegram` path beyond
  the shared client's backward-compatible fields.

## Follow-up (review of PR 1290)

Implemented on top of the original PR: dashboard link when the base URL is
public, one Telegram reply thread per incident, the shared chat title/field
helpers moved out of the Mattermost sender, the group/labels lookup made
optional (sender opt-in plus the `show_context` setting), and a stricter
`chat_id` rule.
