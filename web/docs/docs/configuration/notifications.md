---
sidebar_position: 3
title: Notifications
---

# Notifications Configuration

SolidPing supports multiple notification channels to alert you when incidents occur.

## Supported Channels

| Channel | Status | Configuration |
|---------|--------|---------------|
| [Slack](#slack) | Available | OAuth integration |
| [Slack (webhook)](#slack-webhook) | Available | Incoming webhook URL (one-way, no app install) |
| [Teams (bot)](#teams-bot--the-slack-grade-option) | Available | Azure Bot / Bot Framework (two-way) |
| [Teams (webhook)](#teams-webhook--the-zero-infra-option) | Available | Teams Workflow webhook (one-way) |
| [Discord](#discord) | Available | Bot (OAuth install, two-way) or webhook (one-way) |
| [Email](#email-smtp) | Available | SMTP |
| [Webhooks](#webhooks) | Available | HTTP POST |
| [Google Chat](#google-chat) | Available | Webhook |
| [Mattermost](#mattermost) | Available | Webhook |
| [ntfy](#ntfy) | Available | HTTP push |
| [Gotify](#gotify) | Available | HTTP push |
| [WAHA (self-hosted WhatsApp)](#waha) | Available | Self-hosted WhatsApp HTTP API (unofficial — ban risk) |
| [MQTT](#mqtt) | Available | MQTT broker (Home Assistant, Node-RED, n8n) |
| [Matrix](#matrix) | Available | Client-Server API |
| [Zulip](#zulip) | Available | Bot API |
| [PagerDuty](#pagerduty) | Available | Events API v2 |
| [AI agent (A2A)](../features/ai-agent-a2a.md) | Available | [Agent2Agent protocol](../features/ai-agent-a2a.md) |
| [Pushover](#pushover) | Available | API integration |
| [Web Push](#web-push) | Available | Browser push (VAPID) |
| [SMS / Voice](./sms.md) | Available | [SMS & Voice](./sms.md) (server-provided by default, per-organization Twilio as an override) |
| [SMS Factor](#sms-factor) | Available | SMS Factor API token (SMS only) |
| [WhatsApp](./whatsapp.md) | Available | [Meta WhatsApp Business Cloud API](./whatsapp.md) (instance-level) |
| [Telegram](./telegram.md) | Available | [Telegram Bot API](./telegram.md) (instance-level bot, free per message) |
| [Telegram (your own bot)](#telegram-your-own-bot) | Available | Your own @BotFather bot token + chat id (per organization) |

Only organization admins can add, edit or delete an integration. Every member can
read one, but webhook URLs (Slack, Discord, Google Chat, Mattermost, Teams and
generic webhooks), webhook header values and signing secrets are credentials:
they are shown in full to admins only (since the release after v0.70.0), and other members see
only the scheme and host (`https://hooks.slack.com/…`).

OpenTelemetry (OTLP logs) and Syslog (TCP / TLS) are listed under **Integrations**
too, but they are not notification channels: they stream the audit trail to a log
platform or a SIEM. See
[Audit log → OpenTelemetry (OTLP logs)](../features/audit-log.md#opentelemetry-otlp-logs)
and [Audit log → Syslog (TCP / TLS)](../features/audit-log.md#syslog-tcp--tls).

## Email (SMTP)

Configure email notifications via SMTP.

### Environment Variables

```bash
SP_EMAIL_ENABLED=true
SP_EMAIL_HOST=smtp.example.com
SP_EMAIL_PORT=587
SP_EMAIL_USERNAME=noreply@example.com
SP_EMAIL_PASSWORD=your-smtp-password
SP_EMAIL_FROM=noreply@example.com
SP_EMAIL_FROMNAME=SolidPing
SP_EMAIL_AUTHTYPE=login
SP_EMAIL_PROTOCOL=starttls
SP_EMAIL_INSECURESKIPVERIFY=false
SP_EMAIL_MAX_CONCURRENT_SENDS=2
SP_EMAIL_MAX_SENDS_PER_SECOND=3
```

### Configuration File

```yaml
email:
  enabled: true
  host: smtp.example.com
  port: 587
  username: noreply@example.com
  password: your-smtp-password
  from: noreply@example.com
  from_name: SolidPing
  auth_type: login
  protocol: starttls
  insecure_skip_verify: false
  max_concurrent_sends: 2
  max_sends_per_second: 3
```

### Send pacing

Each email opens its own SMTP connection. Many relays rate-limit new
connections per second per remote IP and drop the excess without an SMTP
reply (logged as `dial failed: EOF`).

| Setting | Env | Default | Description |
|---------|-----|---------|-------------|
| `email.max_concurrent_sends` | `SP_EMAIL_MAX_CONCURRENT_SENDS` | `2` | SMTP connections open at once, process wide |
| `email.max_sends_per_second` | `SP_EMAIL_MAX_SENDS_PER_SECOND` | `3` | SMTP sends started per second, process wide. `0` = unlimited |

`max_concurrent_sends` alone does not cap the rate: a refused connection
returns at once and the next send starts right away. Set
`max_sends_per_second` below your relay's per-IP limit. A send that would
wait more than a few seconds for its turn goes back to the queue and runs
10 to 30 seconds later, without using one of its retries.

An email that fails with a temporary error (connection refused or dropped, a
4xx SMTP reply) is retried after about 1, 5, 15, 15 and 30 minutes (with
±20 % jitter), so a relay that refuses mail for up to about an hour does not
lose it. Email incident alerts get this roughly one hour retry budget. A
retry only targets the recipients not yet delivered: those already served, or
refused permanently (5xx), are not sent to again.

Escalation emails sent to people (users, on-call schedules, all admins) are
retried the same way. A retry is dropped once the incident is acknowledged,
resolved or snoozed. When the relay refuses for its rate, the other emails of
the same step wait for the retry too instead of being sent at once.

### Auth Types

`auth_type` (`SP_EMAIL_AUTHTYPE`) accepts these values:

| Type | Description |
|------|-------------|
| `login` | LOGIN authentication (default, also used when the value is empty) |
| `plain` | PLAIN authentication |
| `cram-md5` | CRAM-MD5 authentication |
| `noauth` | No authentication: `username` and `password` are ignored |

Any other value falls back to `login`.

#### Unauthenticated relay

Use `noauth` for a relay that accepts mail without authentication, such as a
local Postfix or a relay that allowlists the SolidPing server's IP:

```bash
SP_EMAIL_ENABLED=true
SP_EMAIL_HOST=relay.internal
SP_EMAIL_PORT=25
SP_EMAIL_FROM=noreply@example.com
SP_EMAIL_AUTHTYPE=noauth
SP_EMAIL_PROTOCOL=none
```

### Protocol Options

| Protocol | Description |
|----------|-------------|
| `none` | No encryption |
| `starttls` | STARTTLS (default) |
| `ssl` | SSL/TLS |

### Provider Examples

#### Gmail

```bash
SP_EMAIL_HOST=smtp.gmail.com
SP_EMAIL_PORT=587
SP_EMAIL_USERNAME=your-email@gmail.com
# Use App Password, not your account password
SP_EMAIL_PASSWORD=your-app-password
SP_EMAIL_AUTHTYPE=login
```

:::note Gmail App Password
Gmail requires an App Password when 2FA is enabled. Generate one at https://myaccount.google.com/apppasswords
:::

#### SendGrid

```bash
SP_EMAIL_HOST=smtp.sendgrid.net
SP_EMAIL_PORT=587
SP_EMAIL_USERNAME=apikey
SP_EMAIL_PASSWORD=your-sendgrid-api-key
SP_EMAIL_AUTHTYPE=login
```

#### Amazon SES

```bash
SP_EMAIL_HOST=email-smtp.us-east-1.amazonaws.com
SP_EMAIL_PORT=587
SP_EMAIL_USERNAME=your-ses-smtp-username
SP_EMAIL_PASSWORD=your-ses-smtp-password
SP_EMAIL_AUTHTYPE=login
```

#### Mailgun

```bash
SP_EMAIL_HOST=smtp.mailgun.org
SP_EMAIL_PORT=587
SP_EMAIL_USERNAME=postmaster@your-domain.mailgun.org
SP_EMAIL_PASSWORD=your-mailgun-smtp-password
SP_EMAIL_AUTHTYPE=login
```

## Slack

Slack integration uses OAuth for secure access.

### Environment Variables

```bash
SP_SLACK_APP_ID=A0XXXXXXXXX
SP_SLACK_CLIENT_ID=1234567890.1234567890123
SP_SLACK_CLIENT_SECRET=your-client-secret
SP_SLACK_SIGNING_SECRET=your-signing-secret
```

### Configuration File

```yaml
slack:
  app_id: A0XXXXXXXXX
  client_id: "1234567890.1234567890123"
  client_secret: your-client-secret
  signing_secret: your-signing-secret
```

### Signing secret

How Slack reaches SolidPing decides whether the signing secret is needed:

- **HTTP delivery** (the Request URLs of Event Subscriptions, Interactivity and
  Slash Commands point at `/api/v1/integrations/slack/...`): the signing secret
  is **required**. SolidPing checks the signature of every request and rejects
  every request with `401` while `SP_SLACK_SIGNING_SECRET` is unset. The server
  logs a warning at startup when Slack is enabled in HTTP mode without one.
- **Socket Mode** (`SP_SLACK_SOCKET_MODE_ENABLED=true` with
  `SP_SLACK_APP_TOKEN`): the signing secret is not needed. Slack delivers over
  the WebSocket opened with the app token and never calls the HTTP endpoints.

The secret is read when the server starts: after setting it from **Server
settings**, restart the server.

Inbound Slack requests are capped at 1 MiB. A slash command follow-up is only
ever posted to a `https://hooks.slack.com/` response URL.

### Setting Up a Slack App

1. Go to https://api.slack.com/apps
2. Click "Create New App" → "From scratch"
3. Name it "SolidPing" and select your workspace
4. Go to "OAuth & Permissions" and add scopes:
   - `chat:write`
   - `chat:write.public`
   - `channels:read`
   - `im:history` — required for [direct-message capture](#direct-messages-and-the-support-inbox)
5. Go to "Basic Information" to get your credentials
6. Install the app to your workspace

The reference manifests in `wiki/slack/` are the authoritative scope list; the
five above are the minimum for alerting plus DM capture.

### Slash commands

| Command | What it does |
|---|---|
| `/check <url>` | Creates an HTTP check for the URL. |
| `/comment [#42] <text>` | Adds a comment to an incident's timeline. |

`/comment` is the **explicit** way to add a comment from Slack. A slash command
posts nothing visible in the channel, so SolidPing answers with an ephemeral
confirmation and then fans the comment out to every channel attached to the
failing check — including the incident's own Slack thread, so the channel that
typed it still sees it.

Slack's payload for a slash command does **not** include `thread_ts`, so the
command cannot tell which thread it was typed in. The incident is resolved from
the channel instead:

1. An explicit `#42` always wins.
2. Otherwise, if the channel has exactly **one** active incident thread, that is
   the target.
3. Otherwise you get an ephemeral error listing the candidates — SolidPing never
   guesses which incident a note belongs to.

### Running an incident from Slack

A team that lives in Slack can declare, update, resolve and write up an
incident without opening the dashboard:

| Command | What it does |
|---|---|
| `/solidping declare [title]` | Opens a form (title, severity, optional check or group, description) and declares an incident. Its message, with the action buttons, is posted in the channel. |
| `/solidping update [#42] [investigating\|identified\|monitoring] <text>` | Posts a status update: an incident comment, plus an update on every status page the incident is published to. |
| `/solidping resolve [#42] [note]` | Resolves the incident. |
| `/solidping postmortem [#42]` | Drafts the post-mortem of a resolved incident from its timeline and posts a link to it. |

Incident messages also carry a **Post update** button and, once someone has
acknowledged, a **Resolve** button. The **Declare an incident** shortcut opens
the same form from anywhere in Slack.

Every one of these, and the **Acknowledge** button of an alert, acts as
**your SolidPing user**, with your role: link your Slack account first
(Account → Notifications, add your Slack user, or ask an admin to map you on
the Slack channel), and hold the `user` role or above. An unlinked user, a
removed member or a `viewer` gets a private refusal and nothing changes: an
alert they press Acknowledge on keeps escalating. The timeline records both your SolidPing
user and your Slack name, `via slack`.

A declared incident is never resolved automatically by a check recovering:
only a person resolves it. When it names no check it pages the organization's
default channels. The post-mortem draft leaves Root cause, Impact and Action
items for you to write; edit it in the **Post-mortem** tab of the incident page.

### Link previews

When someone pastes a dashboard link to a check or an incident in a workspace
connected to the same organization, the Slack app unfurls it into a short card:

- **Check**: its state (up, down, degraded, paused, no recent data) and for how
  long, then its type, period, uptime over the last 24 hours and when it last ran.
- **Incident**: its number and title, then whether it is ongoing (and
  acknowledged) or when it was resolved and how long it lasted.

Slack fetches this through the app, not as an anonymous visitor, so nothing
becomes public. A link to another organization, or one that does not resolve,
keeps the generic "SolidPing Link" preview.

### Capturing thread replies (`comment_ingestion`)

Each Slack integration has a **"Capture every thread reply as a comment"**
toggle on its edit page, stored as `comment_ingestion`:

| Value | Behavior |
|---|---|
| `explicit` (**default**) | Only `/comment` creates an incident comment. Triage chatter in the thread — "lunch?", "who is on call?" — stays chatter. |
| `all` | Every human reply in a tracked incident thread is saved to the incident timeline. |

An integration created before this setting existed carries no value and is
therefore treated as `explicit`, so no workspace keeps over-capturing after an
upgrade. Bot-authored messages (including SolidPing's own thread replies) are
never ingested in either mode.

### Direct messages and the support inbox

A direct message to the SolidPing bot is captured in the instance
[support inbox](../features/support-inbox.md) instead of being dropped. Channel
messages and `@SolidPing` mentions are unaffected — only `channel_type: "im"` is
captured.

:::warning Existing workspaces must reinstall the app

This needs the `im:history` bot scope, and **Slack does not grant new scopes to
an existing install**. Every workspace that connected before SolidPing started
requesting it keeps its old grant, and Slack simply never delivers `message.im`
to us — so DMs to the bot go nowhere and the inbox looks empty rather than
broken.

Reinstalling the app is the whole fix, and it changes nothing else about the
integration. SolidPing surfaces the state in three places so it does not have to
be discovered from a silence:

- the integration's edit page shows a **"Direct messages are not being
  captured"** banner with a **Reinstall Slack app** button;
- the server logs one warning at boot naming how many workspaces still owe a
  reinstall;
- the `solidping_support_dm_unavailable{channel="slack"}` gauge reports the same
  number for alerting.

Discord needs no equivalent step: its DM support is a gateway intent, not a
user-granted scope.

:::

### Notification Format

Slack notifications include:
- Service name and URL
- Status change (Up → Down, Down → Up)
- Error details (for failures)
- Direct link to the check in SolidPing

## Slack (webhook)

If you cannot install the Slack app (self-hosted without a Slack app, or no workspace admin to approve it), add a **Slack (webhook)** integration. It is a separate type from the OAuth `slack` integration and an organization can use both.

1. In Slack, create an [incoming webhook](https://api.slack.com/messaging/webhooks) and pick the channel.
2. In SolidPing, go to **Integrations** → **New** → **Slack (webhook)**.
3. Paste the URL (`https://hooks.slack.com/services/...`) in **Webhook URL** and save.

The URL must be on `hooks.slack.com`. Other hosts, `http://` and private addresses are rejected when you save.

Every event (created, resolved, escalated, reopened, comment, acknowledged, unacknowledged) is posted as a standalone message that carries the incident reference (`#42`). New organizations get `slack-webhook` in their `default` and `critical` severities. Existing organizations keep their current severities, so add it there yourself.

What it cannot do compared to the Slack app:

- no threads (a webhook returns no message id, so updates are not grouped under the alert)
- no Acknowledge / Escalate buttons
- no slash commands (`/check`, `/comment`)
- no capture of thread replies as incident comments
- no on-call mentions (Slack user ids are only known to the app)

## Microsoft Teams

There are **two** Teams integrations, and they are independent — pick either, or
use both:

| Integration type | What it does | What it needs |
|---|---|---|
| `msteams` | One-way: posts Adaptive Cards into a channel | A Teams Workflow URL. No server configuration, works behind a firewall. |
| `msteams-bot` | Two-way: alerts **plus** `@SolidPing` commands, and incident cards that update in place | An Entra ID app + Azure Bot, and a **publicly reachable HTTPS endpoint**. |

### Teams (webhook) — the zero-infra option

1. In Teams, open **Workflows** → "Post to a channel when a webhook request is
   received"
2. Finish the wizard and copy the workflow URL it gives you
3. Paste it into a `msteams` integration in SolidPing

The legacy "Incoming Webhook" Office 365 connector is retired by Microsoft and
will not work.

### Teams (bot) — the Slack-grade option

:::warning Public HTTPS endpoint required
The Bot Framework has **no Socket-Mode equivalent**: Microsoft's servers push
activities to your instance, they never dial out from it. Your SolidPing
instance must therefore be reachable from the public internet over HTTPS at:

```
https://<your-base-url>/api/v1/integrations/msteams/messages
```

A self-hosted instance behind a firewall or on a private network **cannot use
the Teams bot**. Use the `msteams` webhook integration instead — it only makes
outbound requests.
:::

#### 1. Register the Entra app and Azure Bot

1. In the [Azure portal](https://portal.azure.com), create an **Azure Bot**
   resource (multi-tenant for a shared deployment, single-tenant for your own).
2. Note the **Microsoft App ID** and create a **client secret**.
3. Set the bot's **messaging endpoint** to
   `https://<your-base-url>/api/v1/integrations/msteams/messages`.
4. Enable the **Microsoft Teams** channel on the bot.

#### 2. Configure SolidPing

```bash
SP_MSTEAMS_ENABLED=true
SP_MSTEAMS_APP_ID=00000000-0000-0000-0000-000000000000
SP_MSTEAMS_APP_SECRET=your-client-secret
# Optional: restrict inbound activities to a single Microsoft 365 tenant.
SP_MSTEAMS_TENANT_ID=11111111-1111-1111-1111-111111111111
```

```yaml
msteams:
  enabled: true
  app_id: 00000000-0000-0000-0000-000000000000
  app_secret: your-client-secret
  tenant_id: ""   # empty = multi-tenant
```

`msteams.enabled` defaults to **false** — the bot stays off until you turn it
on, precisely because of the public-endpoint requirement above.

#### 3. Install the app in Teams and link your tenant

1. In SolidPing, create a **Teams (bot)** integration and open it.
2. Click **Download Teams app package** — the zip is generated with your
   instance's app ID and URL already filled in, so nothing has to be edited.
3. In Teams: **Apps → Manage your apps → Upload a custom app**, pick the zip,
   and add SolidPing to a team.
4. Back in SolidPing, click **Connect Microsoft Teams**. You get a one-time
   link code.
5. In a Teams channel the bot was added to, send:

   ```
   @SolidPing link ABCDE-FGHIJ
   ```

   The bot confirms in the channel, and the integration is connected.

Every channel you add the bot to becomes a selectable notification destination;
the first one becomes the default.

:::note Why a link code instead of a tenant ID field
A Microsoft 365 tenant ID is a semi-public identifier, not a secret, so simply
typing one into a form proves nothing — anyone could claim any tenant, and then
receive that tenant's channel names and post into its channels. Bot Framework
has no OAuth redirect that could carry your SolidPing organization through the
install the way Slack's does, so the link code fills that gap: SolidPing issues
it to a signed-in admin of one organization, and it can only be redeemed from
inside a real, Microsoft-signed message. Quoting the code back is what proves
both sides are the same actor.

The code is single-use and expires after 30 minutes. A tenant can be linked to
exactly one SolidPing organization. The command must be run in a team channel,
not a private chat, so the link is visible to your team.
:::

:::caution Who can run the link command
The link code proves that whoever redeems it holds a code issued to a signed-in
SolidPing admin — it does **not** prove that the person redeeming it is an
owner of the Teams team. Microsoft's Bot Connector does not tell a bot the
sender's role, and determining it would require Microsoft Graph permissions and
admin consent that this integration deliberately does not request. In practice
that means **any member of a team the bot has been added to could redeem a
leaked code**.

Treat a link code like a password: generate it when you are ready to use it,
paste it once, and let it expire otherwise.

If a tenant ends up linked to the wrong organization, the tenant's own admin can
recover without SolidPing support: **remove the SolidPing app from the tenant in
Teams**, then reinstall it and link again with a code from the correct
organization. Uninstalling releases the tenant's claim — it is the one lever the
party who actually controls the tenant always holds. (An admin of the holding
organization can also simply delete the integration.)
:::

Publishing to the Teams store is out of scope — custom app upload
("sideloading") is the supported path, which your Teams admin may need to allow
in the Teams admin center.

#### What the bot can do

- Posts an Adaptive Card when an incident opens, **updates that same card** when
  the incident escalates or resolves, and replies under it so a channel shows
  one incident as one grouped conversation.
- Answers `@SolidPing` commands in a channel:
  - `@SolidPing help`
  - `@SolidPing checks list`
  - `@SolidPing results -check <slug>`
  - `@SolidPing incidents list [-check <slug>]`
  - `@SolidPing link <code>` — connects this Microsoft 365 tenant to a
    SolidPing organization (see step 5 above)
- Refuses the commands that change the organization (`checks add`, `checks rm`,
  `config default-channel`) with a pointer to the dashboard. Anyone in the
  tenant can message the bot, and SolidPing cannot yet tell which SolidPing
  user a Teams sender is, so it cannot apply your role: add and remove checks,
  and pick the default channel, in the dashboard.
- Stops routing when the app is removed from the tenant, and resumes on
  reinstall without losing the org's notification wiring.

Personal-scope direct messages are not supported yet.

#### Security

Every inbound activity is authenticated before anything is acted on. The Bot
Connector JWT is verified against Microsoft's published JWKS, and the issuer,
audience (your app ID), signing algorithm, validity window and `serviceurl`
binding are all checked — the `serviceurl` check is mandatory, so a captured
token cannot be replayed with a different body to redirect SolidPing's outbound
calls.

Microsoft's Connector-to-Bot token carries no tenant claim, so tenant identity
comes from the activity body — which is trustworthy precisely because the
request carrying it passed that signature check. Ownership of a tenant is a
separate question, and is what the link code establishes. When
`msteams.tenant_id` is set, activities from any other tenant are rejected.

Notification destinations are held to the same standard. A Teams conversation ID
is discoverable (it appears in "Get link to channel" URLs), so SolidPing only
accepts a destination the bot has actually been added to — enforced when the
channel is picked in the dashboard, when a per-check override is set, and again
at send time. Naming a conversation ID you happen to know is not enough to make
SolidPing post there.

#### Known limitations

- **Managed-identity bots are not supported.** Outbound tokens are minted with
  a client secret, against the multi-tenant endpoint by default or your own
  tenant's endpoint when `msteams.tenant_id` is set. A bot registered with a
  user-assigned managed identity takes its token from the instance metadata
  endpoint instead, which is a different credential model.
- **Teams store publication is out of scope** — custom app upload only.
- **The link command cannot verify the sender is a team owner** — see the
  caution above for the reasoning and the recovery path.

## Discord

Discord comes in two flavours, and an organization may use either.

| | Bot | Webhook |
|---|---|---|
| Setup | Install the SolidPing bot into your server | Paste a webhook URL |
| Alerts | Rich embed | Rich embed |
| One thread per incident | Yes | No — every event is a new post |
| Resolve edits the original message | Yes | No |
| Acknowledge button | Yes | No |
| On-call @-mentions | Yes | No |
| Direct message to one person | Yes | No |
| Slash + mention commands | Yes | No |
| Thread replies → incident comments | Yes (needs the Gateway) | No |
| Needs instance-level configuration | Yes | No |

The bot is the recommended mode when the instance has one. The webhook mode
needs no Discord application, so it is what an instance without a Discord bot
uses, and an integration created before the bot existed keeps working with no
migration.

Which mode an integration uses is decided at send time:

- a bot destination (server and channel, or a direct message) is set: the bot;
- otherwise a webhook URL is set: the webhook;
- otherwise the test and every alert fail with "This Discord integration has no
  destination. Install the bot or add a webhook URL."

### Setting up the bot (organization admins)

1. Open the Discord integration in SolidPing and press **Install Discord bot**.
2. Approve the install for your server in Discord.
3. Back in SolidPing, pick the channel alerts should go to.
4. Optionally turn on **Mention the on-call person** and **Capture every thread
   reply as a comment**.

SolidPing requests only the permissions it uses: View Channel, Send Messages,
Embed Links, Read Message History, Create Public Threads, Send Messages in
Threads and Manage Threads. Manage Threads is what lets SolidPing re-open a
thread Discord auto-archived, so a long incident's "resolved" notice still lands
in the incident's own thread instead of vanishing.

### Direct messages to one person

Discord can page an individual, not just a channel. There are two separate
things with the same name, and they are configured in different places:

| | Personal DM contact | DM destination |
|---|---|---|
| Who sets it up | The member, under **Account → Notifications** | An org admin, on the Discord integration |
| What it is | A notification route the escalation policy pages | A channel destination that happens to be a DM |
| What arrives | Only the incidents that page *you* | Every alert the integration sends |
| Needs an org Discord integration | No | Yes |

#### Connecting your own Discord (members)

Under **Account → Notifications**, the Discord row offers one of two things:

- **Connect Discord** — you have signed in with Discord before, so SolidPing
  already knows your account and binds it in one click;
- **Link Discord** — you have not, so it sends you through Discord once and
  brings you back.

There is deliberately **no field to type a Discord user id into**, and the API
rejects one. A Discord user id is public — anyone can copy a stranger's out of a
Discord client in two clicks — so accepting a typed one would let any user point
our incident DMs at somebody else's account, indefinitely, with nothing telling
that person where the messages came from. Both connect paths are bindings
Discord itself attested, which is why neither needs a verification code.

A DM contact goes through the **instance** bot, the way Telegram does, so it
needs no Discord integration in your organization. It does need the instance to
have a configured bot — the row is simply absent otherwise.

Pages that arrive as a DM carry the same **Acknowledge** button a channel alert
does, and pressing it acknowledges the incident exactly as it would in a channel.
Only someone whose Discord account is connected to a member of that incident's
organization can do so.

#### Routing a check's alerts to one person (admins)

On a bot-installed Discord integration the destination picker has **Channel** and
**Direct message** tabs. The DM tab lists the organization's members whose
Discord account SolidPing can already resolve — an admin mapping, a personal
Discord contact, or a Discord sign-in. It is **not** the server's member list:
reading that needs the privileged `GUILD_MEMBERS` intent, and it would tell us
who is in the server without telling us which SolidPing account any of them is.

A DM destination behaves like a channel one with two differences, both forced by
Discord: a DM cannot host a thread, so follow-ups post as plain messages that
link back to the original instead of threading under it; and the on-call mention
is skipped, because a DM already has exactly one reader.

#### When Discord refuses a DM

Discord will not let a bot DM someone who has direct messages from server members
switched off, who has blocked it, or who shares no server with it. That is not
something an operator can configure around — it is the recipient's own privacy
setting.

**Use the Test button to find out.** On **Account → Notifications** it reports the
refusal in as many words ("open your DMs for server members, or join the server
the bot is in") rather than a generic failure, and the DM tab reports it at pick
time rather than during your first real incident.

When a refusal happens during real paging, SolidPing treats it as *this route
cannot be used* and falls through to the member's next notification route. It is
not counted as a delivery and not reported as an outage.

### Instance-level configuration (operators)

The bot is a single Discord application per SolidPing instance. Configure it
under **Server → Discord**:

| Setting | Env var | Purpose |
|---|---|---|
| Enabled | `SP_DISCORD_ENABLED` | Master switch: nothing Discord (login routes, bot) is mounted without it |
| Client ID | `SP_DISCORD_CLIENT_ID` | Identifies the application during install |
| Client secret | `SP_DISCORD_CLIENT_SECRET` | Completes the install token exchange |
| Bot token | `SP_DISCORD_BOT_TOKEN` | Authenticates every outbound call |
| Public key | `SP_DISCORD_PUBLIC_KEY` | Verifies Discord's signed interaction requests |
| Gateway enabled | `SP_DISCORD_GATEWAY_ENABLED` | Turns on the inbound WebSocket |

#### Discord application setup

Create the application at the [Discord Developer Portal](https://discord.com/developers/applications),
then fill in these pages in the order the portal shows them. **Server → Discord**
and **Server → Authentication** in the dashboard show the exact URLs below for
your instance, each with a copy button. `{SP_BASE_URL}` is your instance's public
address.

1. **OAuth2 → Redirects**: add **both** URIs. Login and the bot install are two
   different flows on the same application, and each one needs its own entry.
   Registering only one makes the other fail with Discord's "Invalid OAuth2
   redirect_uri".
   - `{SP_BASE_URL}/api/v1/auth/discord/callback` (Sign in with Discord)
   - `{SP_BASE_URL}/api/v1/integrations/discord/oauth` (Install Discord bot)
2. **Installation**: scopes `bot`, `applications.commands` and `identify`. Bot
   permissions: View Channels, Send Messages, Embed Links, Read Message History,
   Manage Threads, Create Public Threads, Send Messages in Threads.
3. **General Information → Interactions Endpoint URL**:
   `{SP_BASE_URL}/api/v1/integrations/discord/interactions`. Save it **after**
   `SP_DISCORD_PUBLIC_KEY` is set: Discord probes the URL on save and rejects it
   if SolidPing cannot verify signatures yet. This step is optional when the
   Gateway is on: with no endpoint URL, Discord delivers button presses and
   slash commands over the Gateway instead, which needs no inbound access.
4. **Bot → Privileged Gateway Intents**: enable **Message Content Intent** if
   you turn the Gateway on.

If `SP_BASE_URL` is still `http://localhost:4000`, Discord redirects the browser
to localhost. Set it to the address users reach SolidPing on. The dashboard
warns about this next to the URLs.

`SP_DISCORD_REDIRECT_URL` no longer exists. Both URIs derive from `SP_BASE_URL`,
and setting the variable only logs a warning at startup.

Three things are worth understanding before you turn the bot on:

- **The bot needs all four values, and it fails closed without them.** Discord
  *login* runs on the client id and secret alone, so it is entirely possible
  to have sign-in working and no bot at all. When the bot token or the public
  key is missing, SolidPing does not mount the install routes and the
  dashboard does not offer the install button — the channel is simply not
  offered, rather than dead-ending at Discord. One warning naming the missing
  variables is logged at boot.

- **The public key is not optional.** Discord probes the interactions endpoint
  with deliberately invalid signatures and **deactivates** it if those probes
  are not rejected. With no public key configured, SolidPing rejects every
  interaction rather than trusting it — so buttons and slash commands do nothing
  until the key is set.
- **The Gateway needs the privileged `MESSAGE_CONTENT` intent.** Buttons and
  slash commands arrive over HTTPS when an Interactions Endpoint URL is set, and
  over the Gateway when it is not. Discord has no HTTP event subscription
  for ordinary messages — everything a human *types* (a thread reply that should
  become an incident comment, an `@SolidPing checks list`) only arrives over the
  Gateway. Enable the intent under **Bot → Privileged Gateway Intents** in the
  Discord Developer Portal. Discord grants it freely while your application is
  in fewer than 100 servers and requires a review above that, so request it
  early if you expect to grow. Without the intent the bot connects and looks
  healthy, but every message arrives with empty content and it silently ignores
  everything.

Full operator setup notes live in `wiki/discord/README.md` in the SolidPing
repository.

### Commands

Available as slash commands (`/solidping …`) and as bot mentions
(`@SolidPing …`):

| Command | What it does |
|---|---|
| `checks list` | List monitored checks |
| `checks add <url>` | Start monitoring a URL |
| `checks rm <slug>` | Stop monitoring a check |
| `incidents list [check]` | Recent incidents |
| `comment [#N] <text>` | Add a note to an incident — inside an incident thread the number is optional |
| `config default-channel #channel` | Change where alerts go |
| `help` | Command reference |

`checks add`, `checks rm` and `comment` act as **your SolidPing user**, with
your role: connect your Discord account first (Account → Notifications, or sign
in with Discord), and hold the `user` role or above. `config default-channel`
needs the `admin` role. Anyone else in the server, an unlinked user, a removed
member or a `viewer`, gets a private refusal and nothing changes. `checks
list`, `incidents list` and `help` stay open to everyone in the server. The
audit log records both your SolidPing user and your Discord account.

### Setting up a webhook instead

Use a webhook when this instance has no Discord bot configured (no
`SP_DISCORD_BOT_TOKEN`), or when you only want one-way alerts in a channel.

1. In your Discord server, go to Server Settings → Integrations
2. Click "Webhooks" → "New Webhook"
3. Name it "SolidPing" and select the channel
4. Copy the Webhook URL
5. Add the webhook URL in SolidPing's integration settings

Webhook URL format:

```
https://discord.com/api/webhooks/{webhook.id}/{webhook.token}
```

Only Discord webhook URLs are accepted on save: `https://discord.com/api/webhooks/…`
or `https://discordapp.com/api/webhooks/…` (and their `canary.` / `ptb.`
variants). Anything else is rejected with a validation error.

## Google Chat

Google Chat notifications use incoming webhooks.

### Setting Up Google Chat Webhooks

1. In Google Chat, open the space where you want notifications
2. Click the space name → "Apps & integrations" → "Manage webhooks"
3. Click "Add webhook", name it "SolidPing", and copy the URL
4. Add the webhook URL in SolidPing's integration settings

## Mattermost

Mattermost notifications use incoming webhooks, similar to Slack.

### Setting Up Mattermost Webhooks

1. In Mattermost, go to Main Menu → Integrations → Incoming Webhooks
2. Click "Add Incoming Webhook"
3. Select the channel and fill in the details
4. Copy the webhook URL
5. Add the webhook URL in SolidPing's integration settings

### Mattermost Blocks

Mattermost v11.10 and later can render **Mattermost Blocks**, the structured
card format that replaces legacy message attachments. Turn on **Use Mattermost
Blocks** in the integration settings to send:

- a card with the check name linked to its dashboard page;
- buttons for **Acknowledge** and **Open incident**;
- a click-through link to the incident.

Mattermost Blocks are controlled by the `MmBlocksEnabled` feature flag, which
is enabled by default. The card needs Mattermost v11.10+ and a current web,
desktop or mobile client. If the flag is off or the client is older, the card
is not rendered, so leave this option off on a server that cannot display
Blocks.

Acknowledge is a server-to-server callback: the Mattermost server must be able
to reach SolidPing's public `SP_BASE_URL` .

Acknowledging from Mattermost records the Mattermost username on the incident
event. Mattermost accounts are not mapped to SolidPing users, so the
attribution is a chat identity rather than a dashboard account. The connection
whose card was clicked is not sent a second acknowledgment notice; its original
post is updated in place instead.

Down, escalated, reopened and reminder messages are sent with Mattermost's
`urgent` priority; a degraded incident is `important`; recovery and comment
messages keep the default priority.

## ntfy

[ntfy](https://ntfy.sh) is a simple HTTP-based pub/sub notification service. SolidPing can push notifications to any ntfy topic.

### Configuration

Add a ntfy connection in SolidPing with:
- **Server URL** (setting key `server_url`): `https://ntfy.sh` (or your self-hosted instance)
- **Topic** (`topic`): Your topic name (e.g., `solidping-alerts`)
- **Priority** (`priority`, optional): 1 to 5. Replaces the default priority of every
  alert except recoveries, which stay at the default priority.
- **Access token** (`auth_token`, optional, API only): sent as a bearer token, stored encrypted.

Notifications carry a click-through link to the incident (ntfy's `Click` field) when
SolidPing's base URL is configured. A program reading the topic gets the incident uid from it.

### Example

```
# Subscribe to notifications
ntfy subscribe solidping-alerts
```

## Gotify

[Gotify](https://gotify.net) is a simple self-hosted push notification server, popular
alongside ntfy in the homelab/self-hosted crowd. SolidPing posts alerts to a Gotify
application via its HTTP API.

### Configuration

1. In your Gotify web UI, go to **Apps** and create a new application for SolidPing. Copy
   the generated application token.
2. Add a Gotify connection in SolidPing with:
   - **Server URL**: your Gotify instance's base URL (e.g. `https://gotify.example.com`) —
     Gotify is always self-hosted, there's no default.
   - **Application token**: the token from step 1. Treated as a secret — stored encrypted,
     never shown again after you save it.
   - **Priority** (optional): the default Gotify priority (0-10) for alerts, default `5`. A
     resolved incident always sends at a low priority (2) so a recovery doesn't re-buzz your
     phone the way a page does.

Notifications carry a click-through link to the incident when SolidPing's base URL is
configured, so tapping the push notification opens the incident directly.

## WAHA

[WAHA](https://waha.devlike.pro/) (WhatsApp HTTP API) is a self-hosted service that drives a
WhatsApp account through an unofficial WhatsApp Web client and exposes it as a REST API. It is
open source under Apache-2.0. SolidPing posts alerts to WAHA's `/api/sendText` endpoint.

:::warning
WAHA uses an unofficial WhatsApp client. WhatsApp may ban the number it runs on: use a
dedicated number, and keep another channel in your escalation policy.
:::

### Configuration

Run WAHA on a host SolidPing can reach:

```bash
docker run -d --name waha -p 3000:3000 devlikeapro/waha
```

Then:

1. Open the WAHA dashboard, create a session (the default name is `default`) and scan the QR
   code with WhatsApp until the session status is `WORKING`.
2. Set an API key on the WAHA server (recommended) and configure it in SolidPing so only
   SolidPing can send through the session.
3. Find the destination chat id: a person is `<phone>@c.us` and a group is `<id>@g.us`. List
   the groups the number belongs to with `GET /api/{session}/groups` (send `X-Api-Key` when an
   API key is set).
4. Add a WAHA connection in SolidPing with:
   - **Server URL**: the WAHA base URL (e.g. `https://waha.acme.com`). Private and loopback
     targets are refused under an enforcing egress policy.
   - **API key** (optional, recommended): sent as the `X-Api-Key` header and stored encrypted.
   - **Session**: the WAHA session name, `default` when left empty.
   - **Chat or group id**: a group id (`120363…@g.us`), a person id (`33612345678@c.us`), or a
     bare international number such as `+33 6 12 34 56 78` (normalized to `<number>@c.us`).

Use **Send test** on the connection to verify the session is connected and the API key is
accepted. A disconnected session, a bad API key or a failed delivery is shown in the test result
and in the delivery history.

On a SaaS deployment the WAHA server must be reachable from SolidPing over the public internet;
private addresses are refused unless the operator allows private targets. For an official,
template-based production integration on solidping.io, prefer the
[official WhatsApp channel](./whatsapp.md).

## MQTT

The MQTT channel publishes check states (retained) and incident events to an MQTT broker, for
home automation tools: Home Assistant, Node-RED, n8n.

### Configuration

- **Broker URL**: `mqtt://` or `mqtts://` (TLS), port 1883 or 8883 by default.
- **Username** / **Password** (optional). The password is stored encrypted.
- **State topic**, default `solidping/$org/checks/$check_slug/state`, and **Events topic**,
  default `solidping/$org/events`: templates with the variables `$org`, `$check_slug` and
  `$check_id`. The state topic must name the check.
- **QoS** 0 or 1; **Retain check states** (on by default); **Skip TLS certificate verification**
  for a self-signed broker.

Incident events carry the webhook JSON. Topics, payloads and a Home Assistant example:
[Home Assistant and Node-RED (MQTT)](../features/home-assistant-mqtt.md).

### Also usable by checks

An `mqtt` check can take its broker from this integration instead of repeating the broker URL,
credentials and TLS option: see [the MQTT check](../features/check-types.md#mqtt). Such an
integration cannot be deleted while checks use it.

## Matrix

[Matrix](https://matrix.org) is an open, decentralized chat protocol — the standard for
self-hosted chat (Element, Synapse, Conduit, beeper). SolidPing sends notifications as a
dedicated bot user posting into a room, via the Matrix Client-Server API — no bridge or
generic webhook needed.

### Configuration

Add a Matrix connection in SolidPing with:
- **Homeserver URL**: the base URL of the bot account's homeserver (e.g. `https://matrix.org`,
  or your self-hosted Synapse/Conduit instance). A trailing slash is fine.
- **Access token**: the bot/dedicated user's access token. Treated as a secret — stored
  encrypted, never shown again after you save it.
- **Room**: the room ID (`!abcdef:matrix.org`) or alias (`#alerts:matrix.org`) to post into.
  The bot account must already be invited to and have joined the room — SolidPing does not
  auto-join.

### Creating a bot user and access token

1. Register a dedicated account for SolidPing on your homeserver (don't reuse a personal
   account — the access token can post as that user indefinitely).
2. Get an access token for that account, either:
   - In [Element](https://element.io): sign in as the bot user, then go to
     **Settings → Help & About → Advanced → Access Token**, or
   - Via the API: `POST /_matrix/client/v3/login` with the bot's credentials, which returns
     an `access_token` in the response.
3. Find the room ID: in Element, open the room, go to **Room settings → Advanced**, and copy
   the internal room ID (starts with `!`). A room alias (starts with `#`) also works —
   SolidPing resolves it to the current room ID on every send.
4. Invite the bot account to the room and accept the invite as the bot (join it) — SolidPing
   only posts into rooms the bot is already a member of.

### Limitations

- End-to-end encrypted rooms are not supported (posting into one would require a full Matrix
  crypto SDK). Use an unencrypted room for alerts.
- SolidPing does not auto-join a room on invite — join it manually as the bot account first.

## Zulip

[Zulip](https://zulip.com) is an open-source chat tool whose threading model — every
message lives in a named **topic** inside a stream — maps naturally onto "one thread per
incident". SolidPing posts through Zulip's bot API, using the same topic string for every
lifecycle event of an incident (created, escalated, comments, acknowledgment, resolved) so
Zulip threads the whole incident together automatically, without any extra configuration.

### Configuration

Add a Zulip connection in SolidPing with:
- **Site URL**: your Zulip realm's base URL (e.g. `https://acme.zulipchat.com` for Zulip
  Cloud, or your self-hosted realm's URL).
- **Bot email**: the bot's email identity (e.g. `solidping-bot@acme.zulipchat.com`).
- **API key**: the bot's API key. Treated as a secret — stored encrypted, never shown again
  after you save it.
- **Stream**: the name of the stream (channel) to post into. The bot must already be
  subscribed to it — SolidPing does not auto-subscribe.

### Creating a bot and finding its API key

1. In your Zulip organization, go to **Settings → Personal → Bots** (or, for an
   organization-wide bot, **Organization settings → Bots**) and add a new bot — a
   **Generic bot** is the right type for posting alerts.
2. Zulip shows the bot's email and API key on its bot detail page immediately after
   creation. If you need the key again later, open the bot's row in **Bots** and click the
   key icon to reveal it.
3. Subscribe the bot to the stream you want SolidPing to post into — as an organization
   admin, add the bot's email as a subscriber from **Organization settings → Channels**
   (streams), or invite it into the stream the same way you'd invite any other user.

### Topic per incident

Each incident's Zulip topic is derived deterministically from the check name and the
incident's short reference, e.g. `API health (#42)`, truncated to Zulip's 60-character
topic limit when needed. Every event for that incident reuses the same string, so the
whole lifecycle — the initial alert, any escalation, comments, an acknowledgment, and the
eventual resolution — reads as one continuous thread in Zulip instead of separate,
unrelated messages.

When a check name is long enough that the full string would exceed 60 characters, the
check name is shortened, never the `(#42)` reference — that reference is the only part of
the topic that tells two incidents on the same check apart, so it always survives intact.

## Telegram (your own bot)

The [instance-level Telegram channel](./telegram.md) pages individual users through one
bot the operator hosts. If you would rather own the bot — paste a token, pick a group or
channel, get alerts — add a **Telegram (your own bot)** connection instead. It creates a
per-organization bot channel: each org brings its own @BotFather token and posts into any
chat the bot can message (group, supergroup, channel, or a private chat).

### Configuration

Add a Telegram (your own bot) connection in SolidPing with:

| Setting | Required | Description |
|---------|----------|-------------|
| `bot_token` | yes | The @BotFather token (`123456789:AA…`). Treated as a secret — stored encrypted, never shown again after you save it. |
| `chat_id` | yes | Destination chat: a negative numeric id for groups/supergroups (e.g. `-100200300`), a numeric id for private chats, or `@channelname` (5 to 32 letters, digits or underscores, starting with a letter) for a public channel the bot posts into. |
| `thread_id` | no | Forum-topic id when the destination is a supergroup with topics enabled. `0` (the default) posts without a topic. |
| `format` | no | `html` (default) or `plain`. HTML messages use bold titles; plain messages are literal text. |
| `silent` | no | `true` posts without a notification sound (`disable_notification`). |
| `show_context` | no | `false` drops the Organization, Group and Labels lines. On by default. |

Each alert names the organization, the check group the failing check belongs to (when it is in one) and the check's labels, so a message read on a phone says where the problem sits without opening the dashboard:

```text
🔴 [DOWN] Ping solidping.io
Organization: Acme Inc
Group: Network
Labels: env=prod, group=network
Check: Ping solidping.io
Type: icmp
Cause: timeout
View in SolidPing
```

The last line links to the incident in the dashboard. It is only added when the server's
base URL (`SP_SERVER_BASE_URL`) can open from another device: with the default
`http://localhost:4000`, or any loopback address, the alert carries no link rather than a
dead one.

### Getting a bot token and a chat id

1. Message [@BotFather](https://t.me/BotFather) in Telegram and run `/newbot`. It gives you
   a token like `123456789:AA...`. That is `bot_token`.
2. Add the bot to the destination group or channel and make it a member (for channels,
   an admin with post rights).
3. In SolidPing, paste the token, then tell the bot who you are: open it in Telegram and send
   `/start`, or add it to the group or channel and post a message there.
4. Click **Find my chat** and pick the chat in the list: its ID fills `chat_id`. It works
   before the first save, and is reserved to organization admins. Public channels can also
   use `@channelname`.

*Since v0.78.* **Find my chat** reads the bot's recent updates without consuming them.
It does not work for a bot that already has a webhook, or that another program polls:
enter the chat ID by hand then.

### Troubleshooting a test

*Since v0.78.* A failed **Send test** names the cause:

| Message | What to do |
|---|---|
| *This chat ID belongs to a bot. Enter the ID of the person, group or channel that must receive the alerts.* | The chat ID is a bot's. Use the ID of a person, group or channel. |
| *Telegram does not know this chat. Send /start to the bot, or add it to the group or channel, then test again.* | The person never sent `/start` to the bot, the bot is not in the group or channel, or the ID is wrong. |
| *The bot cannot write to this chat: it was blocked or removed. Unblock it or add it back, then test again.* | The person blocked the bot, or it was removed from the group or channel. |
| *Telegram rejected the bot token. Copy it again from @BotFather.* | The token is wrong or was revoked: get it again with `/token` in @BotFather. |
| *Telegram is limiting this bot. Wait a minute, then test again.* | Transient: wait and test again. |
| *SolidPing could not reach Telegram. Test again in a moment.* | No answer from Telegram. The server log says why (`telegram request failed`): check outbound access to `api.telegram.org`. |
| *This bot is used by another service, so its chats cannot be listed. Enter the chat ID by hand.* | Only from **Find my chat**: the bot has a webhook or another program reads its updates. SolidPing never removes it. |

### Behaviour and limits

- **One thread per incident.** The first alert of an incident is a standalone message;
  the later ones (escalation, acknowledgment, reminder, resolution) reply to it, so a busy
  group keeps each incident together. If that first message was deleted, the next alert is
  posted standalone and becomes the new anchor. Replies stop after 7 days.
- **One-way.** Unlike the instance-level bot there are no Acknowledge buttons or in-chat
  commands.
- **No verify-on-save.** The token and chat id are checked for shape at save time, but not
  probed against the Bot API (a probe would either miss the chat id or spam the chat).
  Wrong credentials surface on the notification's audit trail at send time.
- Unlike the [instance-level Telegram bot](./telegram.md) — one shared bot whose users
  connect their own chats — this channel is a per-org destination. The two can coexist.

## PagerDuty

PagerDuty integration for incident management and on-call alerting, via the
**Events API v2** only — no OAuth, no REST API v2, no schedule import.

### Configuration

Add a PagerDuty connection in SolidPing with:
- **Integration key**: The routing key of a PagerDuty Events API v2 integration

### Setting Up PagerDuty

1. In PagerDuty, open the service that should receive SolidPing's alerts
2. Go to **Integrations** → **Add integration**
3. Choose **Events API v2**
4. Copy the generated integration key
5. Add it in SolidPing's integration settings

### Behavior

- An incident opening (or reopening) sends a `trigger` event; resolving it
  sends a `resolve` event. Both carry the incident's UID as the `dedup_key`,
  so they correlate to **one** PagerDuty incident across its whole lifecycle.
- A comment or an escalation sends **nothing** to PagerDuty: the Events API
  v2 has no note/annotation concept, and reusing the `dedup_key` on a
  `trigger` would re-open an already-resolved incident.
- Severity (`critical`/`error`/`warning`/`info`) is derived from the result
  that triggered or is currently failing the incident.

## Pushover

Pushover delivers real-time notifications to your mobile devices and desktop.

### Configuration

Add a Pushover connection in SolidPing with:
- **User Key** (setting key `user_key`): Your Pushover user key
- **API Token** (setting key `api_token`): Your Pushover application API token

Both are stored encrypted. When you create the integration through the API or
`apply`, use these two keys:

```json
{ "type": "pushover", "name": "Phone", "settings": { "user_key": "u...", "api_token": "a..." } }
```

Integrations saved before v0.39 with the keys `user`/`token` or `userKey`/`apiToken`
are rewritten to `user_key`/`api_token` at startup.

If **Send test** says the integration is missing a setting, nothing was sent:
fill in that field and save before testing again.

### Setting Up Pushover

1. Create an account at https://pushover.net
2. Create a new Application/API Token for SolidPing
3. Add your user key and API token in SolidPing's integration settings

## SMS Factor

[SMS Factor](https://www.smsfactor.com) sends SMS (no voice). An SMS Factor
integration does two things:

- As a channel, it texts every number in `to_numbers` on incident events, like
  any other channel. Comments, acknowledgments and reminders are not sent: each
  would be a paid text.
- When the organization has no Twilio integration, it is also the
  organization's own SMS provider for per-user phone paging (see
  [SMS & Voice](./sms.md#bring-your-own-mode-per-organization-twilio-or-sms-factor)).

### Configuration

| Setting key | Required | Notes |
|---|---|---|
| `token` | yes | API token from [my.smsfactor.com/developers/api-tokens](https://my.smsfactor.com/developers/api-tokens). Stored encrypted, never returned by the API. |
| `sender` | no | Alphanumeric sender registered on your SMS Factor account, 1 to 11 letters, digits or spaces. Empty uses SMS Factor's default sender. |
| `to_numbers` | no | Shared recipients, E.164 (`+33612345678`). Needed for channel sends; leave empty if the integration only serves per-user paging. |

```json
{
  "type": "smsfactor",
  "name": "On-call phone",
  "settings": { "token": "eyJ0...", "sender": "ACME", "to_numbers": ["+33612345678"] }
}
```

On create, and on any update that changes `token`, SolidPing calls SMS Factor
(`GET /credits`) to check the token. A rejected token, or SMS Factor being
unreachable, refuses the save.

Messages are sent as transactional alerts. They carry no `STOP` footer (that
footer is a Twilio/US requirement), and SMS Factor reports no delivery
receipts back to SolidPing. SMS Factor drops an identical message sent to the
same number within an hour.

## Web Push

Web Push delivers browser notifications straight to a user's device — no third-party
service required. It is typically used as an on-call/escalation contact so an operator
gets paged even when the dashboard tab is closed.

Web Push relies on [VAPID](https://datatracker.ietf.org/doc/html/rfc8292) keys that the
server holds. Once configured, each user opts in from their notification settings, and
the browser registers a push subscription.

Pushes for an incident that opens, reopens or escalates, and test pushes, are sent with
`Urgency: high` so that a sleeping phone receives them at once. The other events
(recovery, comments, acknowledgements) use normal urgency.

### Environment Variables

```bash
SP_WEBPUSH_ENABLED=true
SP_WEBPUSH_VAPID_PUBLIC_KEY=your-vapid-public-key
SP_WEBPUSH_VAPID_PRIVATE_KEY=your-vapid-private-key
# contact URI advertised to push services
SP_WEBPUSH_SUBJECT=mailto:admin@example.com
```

### Configuration File

```yaml
webpush:
  enabled: true
  vapid_public_key: your-vapid-public-key
  vapid_private_key: your-vapid-private-key
  subject: mailto:admin@example.com
```

:::note Generating VAPID keys
Generate a VAPID key pair with any web-push tooling (e.g. `npx web-push generate-vapid-keys`).
Keep the private key secret.
:::

## Webhooks

Generic webhooks send an HTTP `POST` with a JSON body to any URL. Every
request is signed per the [Standard Webhooks](https://www.standardwebhooks.com/)
specification, so receivers can verify it came from SolidPing.

:::warning Chat webhook URLs
A generic webhook cannot post to a Discord, Slack or Microsoft Teams webhook URL:
those endpoints reject the SolidPing payload (for example Discord answers
`Cannot send an empty message`). SolidPing refuses to save a generic webhook
pointing at such a URL and names the native integration to use instead.
:::

### Delivery failures

When the most recent notification sent through an integration failed, the
integration page shows a warning banner with the time, the event, the HTTP status
and the error, and the integrations list shows a "Last delivery failed" badge. The
warning disappears after the next successful delivery. The same information is
returned as `lastDeliveryError` (`at`, `eventType`, `error`, `httpStatusCode`) by
the integration API.

On an integration that also streams [audit events](#audit-events), the banner and
the badge show the more recent of the two failures. `lastDeliveryError.source` says
which: `notification` ("The last notification could not be delivered") or
`audit_stream` ("Audit events are not being delivered").

### Payload Format

```json
{
  "type": "incident.resolved",
  "timestamp": "2026-01-15T10:42:00Z",
  "data": {
    "incident": {
      "uid": "550e8400-e29b-41d4-a716-446655440001",
      "kind": "check",
      "startedAt": "2026-01-15T10:30:00Z",
      "resolvedAt": "2026-01-15T10:42:00Z",
      "durationSeconds": 720,
      "title": "api-health is down",
      "failureCount": 3,
      "relapseCount": 0,
      "recoveryPeriodSeconds": null,
      "resolutionType": "auto",
      "regions": {
        "failingRegions": ["eu-west", "us-east"],
        "regionCount": 3,
        "failQuorum": 2
      }
    },
    "check": {
      "uid": "550e8400-e29b-41d4-a716-446655440000",
      "name": "API Health Check",
      "type": "http"
    }
  }
}
```

- `kind` says what the incident is about: `check` (the check is down),
  `degraded` (an intermittence pattern on a check that is usually up) or
  `slo_burn` (an SLO error-budget burn alert). All three use the same event
  types, so read `kind` before treating an `incident.created` as an outage.
- `resolvedAt` and `durationSeconds` are `null` while the incident is active.
- `resolutionType` (`auto`, `manual`, `expired`, `escalated`, `disabled`,
  `check_deleted`, `check_disabled`) is only present once the incident is resolved.
- `acknowledgedAt` is only present once the incident has been acknowledged.
- `recoveryPeriodSeconds` is `null` until the incident has relapsed at least once.
- `regions` holds the slugs (not labels) of the regions that saw the failure,
  how many regions the check runs from and the quorum that makes it down. It is
  omitted when no region is known, and a single-region check gives
  `{"failingRegions": ["eu-west"], "regionCount": 1, "failQuorum": 1}`. It is a
  snapshot taken when the incident opens (or reopens) and refreshed on
  escalation, not the live state.
- `incident.comment` events add `data.comment`
  (`{"text", "authorName", "source"}`).
- `incident.acknowledged` and `incident.unacknowledged` events add
  `data.acknowledgment` (`{"actorName", "via"}`).
- `incident.reminder` events add `data.incident.reminderCount`, the number of
  this reminder (`1` for the first). It is absent on every other event.

### Event Types

| Event | Description |
|-------|-------------|
| `incident.created` | New incident (check started failing) |
| `incident.escalated` | Incident reached an escalation step |
| `incident.reopened` | A resolved incident started failing again |
| `incident.resolved` | Incident resolved (check recovered) |
| `incident.acknowledged` | Someone took the incident |
| `incident.unacknowledged` | The acknowledgment was withdrawn |
| `incident.reminder` | Still open and unacknowledged after the reminder interval (off by default, see [Reminders](/features/incidents#reminders)) |
| `incident.comment` | A comment was added to the incident |

### Webhook Configuration

In the SolidPing dashboard:
1. Go to **Integrations** and add a **Webhook** integration
2. Set the **Webhook URL** to your endpoint and save
3. Open the integration again: the **Signing secret** is shown there, with
   **Copy** and **Rotate** buttons

Custom request headers (for example `Authorization`) are set under **Request
headers** on the integration form, or through the API in `settings.headers`.
Check **Secret** on a header that carries a credential: it goes to
`settings.secretHeaders`, is stored encrypted and is never shown again (see
[Audit events](#audit-events)). Neither can override the three signing headers.

A response with a status code of 300 or more, or no response within 30
seconds, counts as a failed delivery.

### Signature Verification

Each request carries three headers:

| Header | Content |
|--------|---------|
| `Webhook-Id` | Unique ID of this delivery (a UUID). Use it to deduplicate. |
| `Webhook-Timestamp` | Unix timestamp, in seconds, of the delivery |
| `Webhook-Signature` | Space-separated list of `v1,<signature>` entries |

The signature is computed as follows:

1. The signed content is `{Webhook-Id}.{Webhook-Timestamp}.{raw body}`,
   joined with full stops. Use the raw request body exactly as received, not a
   re-serialized copy.
2. The key is the signing secret with its `whsec_` prefix removed, then
   base64-decoded. SolidPing generates 32 random bytes encoded as **standard
   base64 with padding** (the secret ends with a single `=`).
3. The signature is the HMAC-SHA256 of the signed content with that key,
   encoded as standard base64, prefixed with `v1,`.

Accept the request if any entry of `Webhook-Signature` matches. Compare in
constant time, and reject requests whose timestamp is too far from your clock
(the Standard Webhooks libraries allow 5 minutes) to block replays.

```python
import base64
import hashlib
import hmac
import time


def decode_secret(secret: str) -> bytes:
    key = secret.removeprefix("whsec_")
    # Older secrets were URL-safe base64 without padding; the dashboard now
    # shows the same key in standard form. Accept both spellings.
    key = key.replace("-", "+").replace("_", "/")
    return base64.b64decode(key + "=" * (-len(key) % 4))


def verify_webhook(body: bytes, headers: dict, secret: str, tolerance: int = 300) -> bool:
    msg_id = headers["webhook-id"]
    timestamp = headers["webhook-timestamp"]
    if abs(time.time() - int(timestamp)) > tolerance:
        return False

    signed = f"{msg_id}.{timestamp}.".encode() + body
    digest = hmac.new(decode_secret(secret), signed, hashlib.sha256).digest()
    expected = base64.b64encode(digest).decode()

    for entry in headers["webhook-signature"].split():
        version, _, signature = entry.partition(",")
        if version == "v1" and hmac.compare_digest(signature, expected):
            return True
    return False
```

:::tip Standard Webhooks libraries
The official [Standard Webhooks libraries](https://github.com/standard-webhooks/standard-webhooks/tree/main/libraries)
(`standardwebhooks` on PyPI and npm, plus Go, Rust, Java, Ruby, PHP, C# and
Elixir) verify these requests. Pass them the secret exactly as the dashboard
shows it, `whsec_` prefix included. No conversion is needed.
:::

### Rotating the secret

**Rotate** (or `POST /api/v1/orgs/{org}/integrations/{uid}/rotate-secret`)
generates a new secret. The previous one stays valid for 24 hours: during that
window each request carries two `v1,` signatures, one per secret, so receivers
can switch over without dropping deliveries. Rotating again drops the older
secret right away: the current one becomes the previous one.

A secret copied before SolidPing switched to standard base64 is the same key in
another spelling (URL-safe, no padding). It keeps working, no rotation needed.

### Audit events

*Since v0.70.*

A webhook integration can also carry the organization's
[audit log](../features/audit-log.md#streaming-to-a-siem), as it is written. Turn
on **Send audit events** on the integration (admins and owners only) and pick the
categories. The same integration may carry incident notifications, audit events,
or both.

Each audit event is one `POST`, signed like the notifications, with a Standard
Webhooks envelope:

- `type` is `audit.` followed by the event type, for example
  `audit.member.role_changed`. Route on the `audit.` prefix: `incident.*` events
  exist both as notifications and as audit events.
- `timestamp` is when the event was recorded.
- `data` is the event, in the shape of the audit log API, plus `category` and
  `organization`.

```json
{
  "type": "audit.member.role_changed",
  "timestamp": "2026-12-16T09:12:44.512Z",
  "data": {
    "uid": "0b0c6f8e-9a51-4c43-a2a8-0e7d5c1e7f20",
    "eventType": "member.role_changed",
    "category": "member",
    "createdAt": "2026-12-16T09:12:44.512Z",
    "organization": { "uid": "5e6f7a8b-1c2d-4e3f-8a9b-0c1d2e3f4a5b", "slug": "acme" },
    "actorType": "user",
    "actorUid": "1a2b3c4d-5e6f-4a7b-8c9d-0e1f2a3b4c5d",
    "actorName": "alice",
    "actorEmail": "alice@acme.com",
    "sourceIp": "203.0.113.7",
    "userAgent": "Mozilla/5.0",
    "targetUserName": "bob",
    "payload": {
      "target_type": "member",
      "target_uid": "6f7a8b9c-0d1e-4f2a-9b3c-4d5e6f7a8b9c",
      "changes": { "role": { "from": "user", "to": "admin" } }
    }
  }
}
```

`sourceIp` is absent when IP capture is turned off.

- **`Webhook-Id`** is the event `uid`, the same on every retry: deduplicate on it.
  A [failed sign-in](../features/audit-log.md#failed-sign-ins) sent again with a
  higher `payload.count` has `Webhook-Id` `<uid>.<count>`, and the same `data.uid`.
- **`Webhook-Timestamp`** is the time of the attempt, so a retried event still
  passes a 5-minute replay check.
- **Request headers** are sent with audit events too. Mark a header **Secret** (or
  name it `Authorization`, `Cookie`, or with `key`, `token`, `secret` or `password`
  in it, which checks the box for you) and it is stored encrypted, returned by name
  only (`secretHeaderNames` in the API), and never shown again. Over the API, secret
  headers go in `settings.secretHeaders`; an empty value keeps the stored one.
- **Delivery status.** The integration page has an **Audit event delivery** card:
  Delivering, Failing (with the error, the HTTP status, the event it stopped on and
  the next attempt), Paused (the integration, or its type on this server, is
  disabled) or Stopping. It shows when the last event was delivered and how many
  wait (`1000+` past a thousand), and has **Send a test event**, **Retry now** and
  **Skip waiting events**. The test event, `audit.integration.audit_stream.test`, is
  not recorded and works before the stream is on.

A failed audit delivery is retried until it goes through, it is never dropped:
see [Streaming to a SIEM](../features/audit-log.md#streaming-to-a-siem).

#### Example: Splunk HTTP Event Collector

Splunk takes the deliveries on its HEC raw endpoint, with no code in between:

1. In Splunk, **Settings → Data inputs → HTTP Event Collector → New Token**. Name it
   `solidping-audit`, leave **Enable indexer acknowledgement** off, pick an index
   (for example `solidping`) and the `_json` source type. Copy the token.
2. Check that **Global Settings** has **All Tokens** enabled and note the HEC port
   (8088 by default).
3. In SolidPing, add a **Webhook** integration with the URL
   `https://splunk.acme.com:8088/services/collector/raw?sourcetype=_json`.
4. Under **Request headers**, add `Authorization` with the value
   `Splunk <your token>`. **Secret** is checked for you.
5. Turn on **Send audit events**, keep the default categories, save.
6. Click **Send a test event** on the integration page: it should answer `200 OK`.

If you enable indexer acknowledgement on the token, Splunk requires a channel on the
raw endpoint: add `&channel=<a GUID of your choice>` to the URL.

Then list the events, newest first:

```text
index=solidping sourcetype=_json type="audit.*"
| table _time, type, data.actorName, data.actorEmail, data.sourceIp, data.uid
| dedup data.uid
```

#### A generic receiver

For a SIEM that cannot take a webhook directly, this receiver (Python standard
library only) verifies the signature and appends each event to an NDJSON file the
SIEM's agent can read:

```python
import base64, hashlib, hmac, json, os, time
from http.server import BaseHTTPRequestHandler, HTTPServer

SECRET = os.environ["SOLIDPING_WEBHOOK_SECRET"]  # whsec_... from the integration page
KEY = base64.b64decode(SECRET.removeprefix("whsec_"))


def valid(headers, body: bytes) -> bool:
    msg_id, ts = headers["webhook-id"], headers["webhook-timestamp"]
    if abs(time.time() - int(ts)) > 300:
        return False
    digest = hmac.new(KEY, f"{msg_id}.{ts}.".encode() + body, hashlib.sha256).digest()
    expected = base64.b64encode(digest).decode()
    return any(hmac.compare_digest(e.partition(",")[2], expected)
               for e in headers["webhook-signature"].split())


class Receiver(BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers["content-length"]))
        if not valid(self.headers, body):
            self.send_response(401)
        else:
            event = json.loads(body)
            if event["type"].startswith("audit."):
                with open("solidping-audit.ndjson", "a") as out:
                    out.write(json.dumps(event["data"]) + "\n")
            self.send_response(204)
        self.end_headers()


HTTPServer(("0.0.0.0", 8080), Receiver).serve_forever()
```

Put it behind your HTTPS reverse proxy. A delivery that gets no 2xx answer is
retried, so a receiver that is down loses nothing.

## Incident Thresholds

Each check sets when its notifications are sent:

| Setting | Default | Description |
|---------|---------|-------------|
| `confirmationPeriodSeconds` | `120` | Seconds the check must keep failing before the incident opens and `incident.created` is sent. `0` sends it on the first failure |
| `recoveryPeriodSeconds` | `120` | Seconds the check must keep passing before the incident resolves and `incident.resolved` is sent. `0` sends it on the first success |
| `escalationThreshold` | `10` | Failing results an incident counts before `incident.escalated` is sent (once). Not editable |

Both periods accept 0 to 2592000 seconds (30 days). In the dashboard they are
**Confirmation Period** and **Recovery Period** under **Incident tracking**. In
config as code they are `confirmationPeriod` and `recoveryPeriod`, written as
durations (`2m`). Checks with several regions, flap backoff and a worked
timeline: see [Incidents](/features/incidents#thresholds).

### Example

Notify after 5 minutes of failures, resolve after 10 minutes of passing results:

```bash
curl -X PATCH http://localhost:4000/api/v1/orgs/default/checks/{uid} \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"confirmationPeriodSeconds": 300, "recoveryPeriodSeconds": 600}'
```

:::tip On-call rotations
For rotation schedules and multi-step paging (page the next person if nobody acknowledges), see [On-Call & Escalation](/features/on-call).
:::

## Testing Notifications

Test your notification setup:

1. Create a check for a known-failing endpoint
2. Wait for the incident to trigger
3. Verify notifications are received
4. Fix the endpoint and verify resolution notification

Or use the API:

```bash
# Send test notification (requires auth)
curl -X POST http://localhost:4000/api/v1/orgs/default/integrations/{uid}/test \
  -H "Authorization: Bearer $TOKEN"
```
