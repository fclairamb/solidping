# Integrations & Channels

Manage notification integrations (Slack, Discord, email, webhook, Freebox, …)
at the organization level, attach them to individual checks, and handle the
inbound endpoints each provider calls.

> **Naming alignment.** The canonical name for these endpoints is
> **integration** (the umbrella entity — Slack, webhook, email, Freebox).
> **/channels** is kept as a path alias (it is the prior name; "channel"
> survives only as the notify-capable *role*) — the routes are registered
> twice, under both prefixes, and return identical responses.
> **/connections** was the original legacy name and is **removed**.

## Org-level integrations

### GET /api/v1/orgs/:org/integrations (alias: /api/v1/orgs/:org/channels)
List all integrations. Auth: required

### POST /api/v1/orgs/:org/integrations (alias: /api/v1/orgs/:org/channels)
Create a new integration. Auth: required

### GET /api/v1/orgs/:org/integrations/:uid (alias: /api/v1/orgs/:org/channels/:uid)
Get an integration. Auth: required

### PATCH /api/v1/orgs/:org/integrations/:uid (alias: /api/v1/orgs/:org/channels/:uid)
Update an integration. Auth: required

### DELETE /api/v1/orgs/:org/integrations/:uid (alias: /api/v1/orgs/:org/channels/:uid)
Delete an integration. Auth: required
`409 CONFLICT` when mqtt checks take their broker from this MQTT integration
(their `connectionUid`): the title names the checks. Disabling it is allowed; those
checks then report an error at each run.

### POST /api/v1/orgs/:org/integrations/:uid/rotate-secret
Rotate the integration's shared secret (e.g. a webhook signing key). The old
secret stops working immediately. Auth: required

### POST /api/v1/orgs/:org/integrations/:uid/test
Send a test notification through the integration. Auth: required

## OTLP logs integrations (spec 2026-12-16-05)

`type: "otlp-logs"` ("OpenTelemetry (OTLP logs)") is an audit log destination:
it streams the audit trail as OTLP/HTTP logs and cannot notify
(`CanStreamAudit` only). Settings: `url` (required, the full logs URL, used as
is, through the sender URL and egress checks), `headers`, `secretHeaders`
(sealed, returned as `secretHeaderNames`, an empty value keeps the stored one),
`compression` (`gzip` default, or `none`) and `serviceName` (default
`solidping-audit`). `Content-Type`, `Content-Encoding`, `Content-Length` and
`User-Agent` in either header set are a `400`.

- Created without `auditStream`, the stream is enabled with the default
  categories; `auditStream.enabled: false` creates it off.
- `isDefault: true` on a create or a PATCH is a `400`: the type cannot notify.
- `POST /:uid/test` answers `400` (not notifiable): use
  `POST /:uid/audit-stream/test`. Checks, severities and escalation steps never
  take it.
- Record mapping: `docs/features/audit-log.md` § OpenTelemetry (OTLP logs),
  built by `auditstream/otlp`.

## Syslog integrations (spec 2026-12-16-06)

`type: "syslog"` ("Syslog (TCP / TLS)") is an audit log destination like
`otlp-logs` (`CanStreamAudit` only): RFC 5424 messages over TLS (RFC 5425) or
plain TCP (RFC 6587). Settings: `host` (required, through the egress check),
`port` (default 6514 with TLS, 514 without), `transport` (`tls` default, or
`tcp`; UDP is refused), `caCertificate`, `clientCertificate`, `clientKey`
(sealed, listed in `settingsPrivateKeys`, never returned; absent from a PATCH
keeps it, `""` clears it), `serverName`, `framing` (`octet-counting` default or
`newline`), `facility` (name or 0-23, default `logaudit`), `appName` (default
`solidping`), `hostname` (default the host of `server.base_url`).

- `400 VALIDATION_ERROR`, naming the field: no host, a non-public host when the
  egress policy enforces, an unknown transport, a TLS field with `tcp`, a
  certificate that does not parse, an expired certificate (with its date), a key
  without its certificate (or the reverse) or that does not match it, a bad
  port, framing, facility, app name or hostname. There is no skip-verify option.
- Same create rules as `otlp-logs`: streams by default, never `isDefault`,
  `POST /:uid/test` is a `400`.
- `POST /:uid/audit-stream/test` dials a fresh connection, sends the test event,
  probes and closes. Delivery keeps one connection per stream per process
  (`notifications/syslog_pool.go`), closed after 5 minutes idle and at shutdown.

## Audit stream (spec 2026-12-16-02)

A webhook, an `otlp-logs` or a `syslog` integration can stream the organization's audit
trail to a SIEM, in order and at least once. Writes are admin-only.

`POST` / `PATCH /orgs/:org/integrations[/:uid]` accept:

```json
"auditStream": { "enabled": true, "categories": ["auth", "member"] }
```

- `400 VALIDATION_ERROR` when the type cannot stream (webhook, otlp-logs and syslog only), a category
  is unknown, or `enabled` is true with an explicitly empty `categories`.
- `categories` omitted on enable: the default set (`auth`, `member`,
  `integration`, `escalation_policy`, `oncall_schedule`, `status_page`,
  `maintenance_window`, `team`, `config`, `org`, `agent`, `private_region`).
  Opt-in: `check`, `incident`, `statuspage`, `status_update`, `region`,
  `discovery`. `auditStream` omitted on a PATCH: untouched.
- A new stream starts at its enable time (its own `enabled` event comes first).
- Disabling the stream, disabling or deleting the integration records its event
  first; the stream delivers up to it (the last word), for at most one hour,
  then applies the change. A disabled integration pauses the stream (cursor
  kept, backlog delivered on re-enable).

`GET` (list and detail) returns `auditStream: {enabled, categories, status}`;
`status` (while enabled) has `state` (`active`, `failing`, `paused` with
`pausedReason` `integration_disabled` / `type_disabled_on_server`, `stopping`
with `stopReason`), `lastSuccessAt`, `lastEventAt`, `consecutiveFailures`,
`failingSince`, `nextAttemptAt`, `lastError {at, eventUid, eventType, error,
httpStatusCode}`, and on the detail only `pendingCount` (capped at 1000) and
`oldestPendingAt`. `lastDeliveryError` is the more recent of the notification
and the stream failure, with `source` (`notification` or `audit_stream`).

Delivery: one Standard Webhooks request per event, body
`{"type": "audit.<eventType>", "timestamp": <createdAt>, "data": <wire event>}`,
`Webhook-Id` = the event uid (`<uid>.<count>` for a grown failed sign-in fold),
signed with the integration's secret(s). Any failure keeps the cursor and
retries with a backoff of 30 s, 1 min, 2 min, 5 min, 15 min, 30 min, then 1 h
(a longer `Retry-After` wins); it never gives up.

Webhook `settings.secretHeaders` (`{"Authorization": "..."}`) are sealed at
rest, applied after `headers`, and returned by name only (`secretHeaderNames`).
In a PATCH the object replaces the set; a header sent as `""` keeps its stored
value. A name also in `headers`, or a signing header, is refused (`400`).

### POST /api/v1/orgs/:org/integrations/:uid/audit-stream/test
Sends one synthetic `integration.audit_stream.test` event (never written to the
trail) through the sink, synchronously; answers like `/test`. Works whether or
not the stream is enabled. Auth: admin

### POST /api/v1/orgs/:org/integrations/:uid/audit-stream/retry
Makes the stream due now. `204`; `404` without a stream. Auth: admin

### POST /api/v1/orgs/:org/integrations/:uid/audit-stream/skip
Moves the cursor to now and records `integration.audit_stream.skipped`
(`reason: "admin"`, `from`, `to`, `skipped_count`), which the receiver gets
next: the only way an event is ever not delivered on purpose. `204`; `404`
without a stream. Auth: admin

## Member identity mapping (Slack)

"Who is this org member on this integration instance" — the Slack user id used
to mention the on-call person in channel alerts. Deliberately separate from
`user_contacts`: contacts are *how to page me* (and carry verification state),
identities are *who I am there*. Nothing in the paging path reads them, so a
wrong mapping can annoy but can never misdirect a page.

Slack and bot-mode Discord integrations support identities; Teams is out of
scope, and other types return `400 VALIDATION_ERROR`. A legacy webhook-mode
Discord integration cannot mention anyone — a webhook post has no identity
behind it and cannot ping a user id — so mentions are gated on `UsesBot()` as
well as on the `mention_on_call` flag.

### GET /api/v1/orgs/:org/integrations/:uid/identities
List every member with their mapping status on this integration. Never calls
Slack. Auth: required (any member).

```json
{ "data": [
  { "userUid": "…", "email": "alice@acme.test", "name": "Alice",
    "status": "matched", "externalId": "U123ABC",
    "displayName": "Alice A", "source": "auto" }
] }
```

`status` is `matched`, `notFound`, or `ambiguous`. `source` is `auto` (email
auto-match) or `manual` (an admin picked it).

### POST /api/v1/orgs/:org/integrations/:uid/identities/sync
Re-run the email auto-match (`users.lookupByEmail`, which the bot's existing
`users:read.email` scope already covers). Auth: **admin**.

Returns the post-sync state plus `matchedCount` / `notFoundCount` /
`ambiguousCount`. Manual rows are never overwritten; a workspace account two
members both resolve to is reported ambiguous and written nowhere. `409` when
the integration has no connected workspace.

### PUT /api/v1/orgs/:org/integrations/:uid/identities/:userUid
Manual override — body `{ "externalId": "U123ABC", "displayName": "Alice" }`.
Auth: **admin**. `409` when that workspace user is already mapped to another
member.

### DELETE /api/v1/orgs/:org/integrations/:uid/identities/:userUid
Clear a member's mapping. Idempotent, `204`. Auth: **admin**.

### Slack settings: `mention_on_call`
A Slack integration's `settings.mention_on_call` (boolean) makes
`incident.created` and `incident.escalated` channel messages lead with a
mention of everyone the effective escalation policy's first step would page —
schedule targets resolved through the on-call resolver plus direct `user`
targets, deduplicated and ordered by display name. Members with no identity are
named in plain text (no ping). Resolved/reopened messages are always
mention-free. Defaults to `false`, so integrations created before this field
existed are unchanged; a **newly installed** Slack integration gets `true`.

## Check notify channels

Manage the notify-capable integrations ("channels") attached to individual
checks. Canonical path is `/integrations`; `/channels` is the alias for the
notify role. Both return identical responses.

### GET /api/v1/orgs/:org/checks/:check/integrations (alias: /channels)
List all notify channels for a check. Auth: required

### PUT /api/v1/orgs/:org/checks/:check/integrations (alias: /channels)
Set (replace) all notify channels for a check. Auth: required

### POST /api/v1/orgs/:org/checks/:check/integrations/:connection (alias: /channels)
Add a notify channel to a check. Auth: required

### DELETE /api/v1/orgs/:org/checks/:check/integrations/:connection (alias: /channels)
Remove a notify channel from a check. Auth: required

### GET /api/v1/orgs/:org/checks/:check/integrations/:connection (alias: /channels)
Get channel-specific settings for a check. Auth: required

### PATCH /api/v1/orgs/:org/checks/:check/integrations/:connection (alias: /channels)
Update channel-specific settings for a check. Auth: required

## Slack

Inbound endpoints for the Slack app, plus the install helpers.

### GET /api/v1/integrations/slack/oauth
Slack OAuth callback handler. Auth: public (Slack flow)

### POST /api/v1/integrations/slack/events
Slack Events API webhook. Auth: Slack signature verification

### POST /api/v1/integrations/slack/command
Slack slash command handler. Auth: Slack signature verification

### POST /api/v1/integrations/slack/interaction
Slack interactive component handler. Auth: Slack signature verification

### GET /api/v1/integrations/slack/install
Entry point for the "Add to Slack" flow — redirects to Slack's authorize URL.
Auth: public

### GET /api/v1/integrations/slack/socket/status
Report whether the Slack socket-mode connection is up (deployments that use
socket mode instead of public webhooks). Auth: public

### POST /api/v1/orgs/:org/integrations/slack/install-url
Build an org-scoped Slack install URL (carries the org in the OAuth state).
Auth: required

### GET /api/v1/orgs/:org/channels/:uid/slack/destinations
List the Slack channels/DMs the connected workspace can post to, for the
destination picker. Auth: required

## Discord

Inbound endpoints for the Discord bot, plus the install helper. A Discord
integration may also be in **legacy webhook mode**, which uses none of these:
it holds only a `webhook_url` and is created through the normal
`POST /orgs/:org/integrations`. Which mode an integration is in is a property
of its settings (`guild_id` + `channel_id` present = bot mode), not a separate
connection type.

### GET /api/v1/integrations/discord/oauth
Bot-install OAuth callback. Validates the CSRF state, exchanges the code,
records the guild→org mapping and creates/updates the integration, then
redirects into the dashboard on that integration. Auth: public (Discord flow)

### POST /api/v1/integrations/discord/interactions
Discord's single callback for buttons and application commands.
Auth: **Ed25519 signature verification** (`X-Signature-Ed25519` /
`X-Signature-Timestamp` over `timestamp + body`), plus a five-minute freshness
bound on the timestamp.

Unlike the Slack middleware, this one does **not** fall through when no public
key is configured — it rejects everything. The endpoint acknowledges and
escalates incidents, and Discord probes it with deliberately invalid signatures
and deactivates it if a probe is not answered 401.

Type-1 (PING) interactions are answered with a type-1 (PONG) before any other
handling; that handshake is how Discord validates the URL at configuration time.

### GET /api/v1/integrations/discord/gateway/status
Report the state of the outgoing Discord Gateway (WebSocket) connection —
enabled, connected, guild count, last connected time, last error, bot user id.
Never contains the bot token. Auth: public

### POST /api/v1/orgs/:org/integrations/discord/install-url
Build an org-scoped Discord bot install URL (carries the org in the OAuth
state). Optional body `{ "channelUid": "<uid>" }` targets an existing
integration so the callback updates it instead of creating a second one.
Auth: required

There is deliberately **no** unauthenticated install entry point (Slack has one
for its Marketplace listing): an anonymous Discord install would have to trust a
caller-supplied org, which is the hole the Slack org-scoped endpoint closed.

### GET /api/v1/orgs/:org/channels/:uid/discord/destinations
List the guild's postable text channels for the destination picker. Voice and
category channels are filtered out — they are returned by Discord's channel
list but would silently fail at send time. Auth: required

```json
{ "channels": [ { "id": "…", "name": "alerts", "type": 0 } ],
  "guildId": "…", "guildName": "acme", "connected": true }
```

Errors: `404` unknown integration or org, `400` not a Discord integration,
`409 CHANNEL_NOT_CONNECTED` for a webhook-only integration or an instance with
no bot token, `502` when Discord itself cannot be reached.

## Microsoft Teams (bot)

Inbound and setup endpoints for the two-way Teams bot (connection type
`msteams-bot`). Distinct from the one-way `msteams` Teams Workflow webhook,
which needs no endpoints at all.

Note: `msteams-bot` connections cannot be created through
`POST /orgs/:org/integrations` — that returns a validation error, like Slack.
They are created by the link-code flow below.

### POST /api/v1/integrations/msteams/messages
Bot Framework messaging endpoint — Microsoft posts every activity here.
Auth: Bot Connector JWT, verified against Microsoft's JWKS (issuer, audience =
app ID, validity window, `serviceurl` claim, optional tenant allow-list).
Returns 503 while `msteams.enabled` is false.

Destination selections (the connection's `channel_id` and the per-check
`conversation_id` override) are validated against the connection's captured
`destinations` on every write and again at send time — a Teams conversation ID
is discoverable, so naming one is not authorization to post there.

### POST /api/v1/orgs/:org/integrations/msteams/link-code
Mint a one-time code that binds a Microsoft 365 tenant to this organization.
The org comes from the verified route context, and the tenant is written
server-side only when the code is quoted back from a signature-verified Bot
Framework activity (`@SolidPing link <code>`) — a tenant id is never accepted
from the client. Auth: required

### GET /api/v1/orgs/:org/integrations/msteams/status
Report whether the Teams bot is enabled and configured on this instance, the
messaging endpoint Microsoft must be able to reach, the Entra app id, the
single-tenant pin, and how many tenants have a live install. Auth: required
(these fields identify the deployment and its customers, so they are not
served anonymously).

### GET /api/v1/orgs/:org/integrations/msteams/manifest.zip
Download the generated Teams app package (manifest.json + icons) pre-filled
with this instance's app ID and public URL. Auth: required

### GET /api/v1/orgs/:org/channels/:uid/msteams/destinations
List the conversation references captured when the bot was added to Teams
channels, for the destination picker. Unlike Slack this reads stored state —
a Teams bot cannot enumerate channels it was never added to. Auth: required

## Telegram

Inbound endpoint for the instance-level Telegram bot. Telegram is a **direct
channel**, not a connection type: there is no `telegram` integration row to
create, only one instance bot (`SP_TELEGRAM_*`) and per-user connected chats.

### POST /api/v1/integrations/telegram/webhook
Bot API webhook — Telegram posts `message` and `my_chat_member` updates here.
Auth: the `X-Telegram-Bot-Api-Secret-Token` header only, compared constant-time
against the resolved webhook secret (`SP_TELEGRAM_WEBHOOK_SECRET`, or the
auto-generated `telegram.webhook_secret` system parameter) **before the body is
parsed**. Telegram does not sign its payloads, so that header is the only line
of defense; a missing or mismatched value is a bare `403` with no body detail.
The body is capped at 1 MiB before the check.

Registered whenever `telegram.Configured()` — a bot token is enough. It is
deliberately NOT gated on `Active()`: on a first boot the bot @username is not
known yet, and a route that was never registered could not be repaired without
a restart.

Once authenticated the handler **always** answers `200`, including for update
types it does not implement — Telegram retries any non-2xx forever.

Handled updates: `/start <token>` (redeems a single-use connect token and
creates the verified contact), `/stop` and `/unlink` (delete every contact for
the chat), and `my_chat_member` reporting the bot was blocked or kicked (same
deletion). Everything else is info-logged and acknowledged.

## Freebox

### POST /api/v1/orgs/:org/integrations/freebox/pair
Start pairing with a Freebox — the user must then physically authorize the app
on the box. Auth: required

Body: `{"name": "...", "baseUrl": "..."}`, both optional. `baseUrl` defaults to
`http://mafreebox.freebox.fr` and is validated (spec 2026-09-25-31) before any
request is made: no userinfo; a private-range IP or a `*.freebox.fr` host may
use `http://` (or `https://`), anything else needs `https://` and a port of
80, 443 or 8443; a non-IP, non-`*.freebox.fr` host is always rejected. A value
outside this contract → `400 VALIDATION_ERROR`. On a SaaS deployment the
override is disabled entirely — only the default is accepted — since pairing
is meant to run from the member's own network or a private-location agent,
never a shared worker.

### GET /api/v1/orgs/:org/integrations/freebox/pair/:uid/status
Poll the pairing state until it is granted (or refused). Auth: required

### GET /api/v1/orgs/:org/integrations/freebox/:uid/lan-hosts
List the LAN hosts the paired Freebox knows about. This is where Freebox LAN
listing lives — it is **not** part of the discovery API. Auth: required.
Errors: `409 FREEBOX_NOT_GRANTED` when the integration is not paired,
`404 NOT_FOUND` when there is no such Freebox integration.
