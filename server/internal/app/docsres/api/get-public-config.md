# Public browser-safe configuration

`GET /api/v1/config`

Unauthenticated configuration blob the dashboard reads at boot, before
any login. Contains **only** non-secret, browser-safe values; no
parameter marked `secret` in the system-parameter registry is ever
exposed here (in particular `posthog.personal_api_key` is not).

When a feature is disabled its configuration fields are **omitted**
rather than returned empty — e.g. with PostHog unconfigured the
response is exactly `{"posthog": {"enabled": false}}`. The same rule
applies to `whatsapp` and `telegram`: `whatsapp` is a single resolved
boolean, and `telegram` emits its public bot username only while it is
enabled.

## Authentication

None, public endpoint.

## Responses

### 200

Public configuration

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `posthog` | PublicPostHogConfig | no |  |
| `posthog.enabled` | boolean | yes | Resolved enablement, i.e. `posthog.enabled == true` **and** a non-empty `posthog.project_api_key`. False on any deployment that has not explicitly configured a project key. |
| `posthog.projectApiKey` | string | no | Public `phc_…` browser ingestion key. Present **only** when `enabled` is true; omitted entirely otherwise. |
| `posthog.host` | string | no | PostHog ingestion host. Present **only** when `enabled` is true; omitted entirely otherwise. Example: `"https://eu.i.posthog.com"`. |
| `whatsapp` | PublicWhatsAppConfig | no | Instance-level WhatsApp capability flag. The dashboard reads it to decide whether to offer the WhatsApp notification-contact type and the `whatsapp` severity channel. No credential, phone-number id, WABA id or template name is ever exposed here. |
| `whatsapp.enabled` | boolean | yes | Resolved enablement, i.e. `whatsapp.enabled == true` **and** a non-empty access token **and** a non-empty phone-number id. False on any deployment that has not configured a WABA. |
| `telegram` | PublicTelegramConfig | no | Instance-level Telegram capability flag. The dashboard reads it to decide whether to offer the "Connect Telegram" action and the `telegram` severity channel. The bot token and the webhook secret are never exposed here; the bot *username* is public by nature (anyone can find the bot in Telegram) and the browser needs it to build the connect deep link. |
| `telegram.enabled` | boolean | yes | Resolved enablement, i.e. `telegram.enabled == true` **and** a non-empty bot token **and** a non-empty bot username. False on any deployment that has not configured a bot. |
| `telegram.botUsername` | string | no | The bot's @username without the leading '@'. Present only when `enabled` is true. Example: `"solidping_bot"`. |
| `telegram.loginEnabled` | boolean | no | Present and true when Sign in with Telegram is on (`SP_TELEGRAM_LOGIN_ENABLED`). A connected chat then also signs in to the account, so the dashboard asks for the current password before minting a connect link. |
| `ai` | object | no | Whether AI-authored js checks are offered (an AI provider is configured, SP_AI_PROVIDER). |
| `ai.enabled` | boolean | yes |  |
| `githubStar` | object | no | Whether the "star on GitHub" sidebar link and one-time prompt are shown (SP_APP_STARPROMPT, default true). |
| `githubStar.enabled` | boolean | yes |  |
| `bugReport` | object | no | Whether the in-app bug-report button is offered (needs a GitHub issues token and repo). |
| `bugReport.enabled` | boolean | yes |  |
| `heartbeat` | object | no | Embedded TCP/UDP heartbeat push transports. Ports are 0 when the transport is off. |
| `heartbeat.tcpEnabled` | boolean | yes |  |
| `heartbeat.udpEnabled` | boolean | yes |  |
| `heartbeat.host` | string | yes | Hostname devices should send beats to (from the base URL, no port). Empty when unknown. |
| `heartbeat.tcpPort` | integer | yes |  |
| `heartbeat.udpPort` | integer | yes |  |
| `runMode` | string | no | Server run mode (`normal`, `demo` or `test`). |
| `deploymentMode` | string | no | One of: `saas`, `self-hosted`. |
| `autoPersonalOrg` | boolean | no | Whether a user who signs in belonging to no organization gets a personal one (`auth.auto_personal_org`, on by default in SaaS mode). |
