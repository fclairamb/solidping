---
model: sonnet
effort: high
pr: own
automerge: false
---

# Telegram bot setup: a failed test names the wrong cause, and nothing helps find the chat ID

GitHub Issue: https://github.com/fclairamb/solidping-business/issues/226

## Source

Someone setting up a **Telegram (your own bot)** integration on the hosted dashboard needed several **Send test** attempts, and as many edits of the chat ID, before one was delivered. In order they saw a transport error with no reason, `chat not found`, then `bot was blocked by the user`, although nobody had blocked the bot: the chat ID entered was a bot's.

The report is right on the wrong class, the raw Go error, the thin hint and the unlogged transport error. One precision: `ContactDisabling` is not used for a `telegram-bot` integration. It only acts on the personal contacts of the instance-level bot (`server/internal/jobs/jobtypes/job_escalation_step_telegram.go:456`), so no integration was disabled by the wrong class.

## Problem

1. **Wrong class.** Telegram answers `403 Forbidden: the bot can't send messages to the bot` when `chat_id` is a bot's ID. `descriptionClasses` (`server/internal/integrations/telegram/client.go:594`) has no fragment for it, so the bare-403 fallback of `classifyError` (`client.go:642`) returns `ErrBotBlocked`.
2. **Raw error in the UI.** `TestIntegration` (`server/internal/handlers/integrations/service.go:2496`) puts `sendErr.Error()` in `error`. `code` only knows `INTEGRATION_MISCONFIGURED`, so the dashboard cannot tell the cases apart. `TestNotificationSection` (`web/dash0/src/components/integrations/integration-form.tsx:343`) prints the chain as is, in English, in a badge: `— · 53 ms — sending telegram message: telegram: chat not found (http 400, code 400): Bad Request: chat not found`. The onboarding checklist (`web/dash0/src/components/dashboard/onboarding-checklist.tsx:126`) shows the same text in a toast.
3. **No way to find the chat ID.** `form.telegramChatIdHint` lists the formats, not where the value comes from, nor that a person must first send `/start` to the bot. The docs (`web/docs/docs/configuration/notifications.md`, "Getting a bot token and a chat id") tell the reader to open a URL holding the bot token in a browser.
4. **Silent transport error.** `Client.call` (`client.go:566`) drops the cause of `httpClient.Do`, on purpose, because a `*url.Error` prints the URL and the URL holds the bot token. Nothing is logged either, so a timeout, a DNS failure and a refused connection look the same to the operator.

## Why a spec

- API: new `code` values on the test result and a new endpoint, both OpenAPI changes.
- Product decision: how "Find my chat" behaves (see the open questions).
- Size: more than 4 source files (client, service, handler, route, OpenAPI, form, hooks, 12 locales).

## Proposal

### 1. Classify (`server/internal/integrations/telegram/client.go`)

- Add `ErrChatIsBot` ("telegram: the chat id belongs to a bot"), with the fragment `can't send messages to the bot`. Check that `can't send messages to bots`, the other wording Telegram uses, matches too.
- Map `can't initiate conversation with a user` to `ErrChatNotFound`: it is also a bare 403 today, and its remedy is the same `/start`.
- `FailureReason`: `telegram_chat_is_bot`. Add it to `web/dash0/src/lib/channel-labels.ts` and to the delivery-reason labels of the 12 `common.json`, next to `telegram_chat_not_found`.
- `ContactDisabling` stays true for `ErrChatIsBot`: such a contact can never receive a page, which is what happens today through the fallback. Other unknown 403s keep the fallback.

### 2. Log the transport cause, without the token

- In `Client.call`, log a warning (`slog.WarnContext`) with the Bot API method and the cause passed through `httpclientpool.RedactURLError` (`server/internal/httpclientpool/redact.go`), which keeps only `scheme://host`.
- The error returned to callers keeps its current text: it is stored and shown to members, and a cause can name an internal proxy. Give it its own sentinel, `ErrTransport`, which still matches `ErrRequestFailed`, so step 3 can recognize it.

### 3. Tell the dashboard which failure it is

- `TestIntegration` sets `IntegrationTestResult.Code` for a `telegram-bot` integration. `error` keeps the technical text, for API callers.

| Class | `code` | Message in the dashboard |
|---|---|---|
| `ErrChatIsBot` | `TELEGRAM_CHAT_IS_BOT` | This chat ID belongs to a bot. Enter the ID of the person, group or channel that must receive the alerts. |
| `ErrChatNotFound` | `TELEGRAM_CHAT_NOT_FOUND` | Telegram does not know this chat. Send /start to the bot, or add it to the group or channel, then test again. |
| `ErrBotBlocked` | `TELEGRAM_BOT_BLOCKED` | The bot cannot write to this chat: it was blocked or removed. Unblock it or add it back, then test again. |
| `ErrUnauthorized` | `TELEGRAM_UNAUTHORIZED` | Telegram rejected the bot token. Copy it again from @BotFather. |
| `ErrRateLimited` | `TELEGRAM_RATE_LIMITED` | Telegram is limiting this bot. Wait a minute, then test again. |
| `ErrTransport` | `TELEGRAM_UNREACHABLE` | SolidPing could not reach Telegram. Test again in a moment. |

- Extend the `code` enum of `ChannelTestResult` in `server/internal/app/openapi/openapi.yaml`, regenerate `server/pkg/client`, and update the `IntegrationTestResult` type in `web/dash0/src/api/hooks.ts`.
- One helper maps a code to its translated message. `TestNotificationSection` and the onboarding toast both use it. An unknown code, or none, falls back to `error` as today.
- Show the message in the design-reference `Alert`, not in a `Badge`: it is a sentence and must wrap on a phone. Keep the test ID `webhook-test-result`.

### 4. "Find my chat"

- `Client.RecentChats(ctx)` calls `getUpdates` with `limit: 100` and `timeout: 0`, and returns the distinct chats of `message`, `channel_post` and `my_chat_member`, most recent first. Skip a chat where the bot's new status is `left` or `kicked`.
  - Never send `offset`: a positive one confirms updates and a negative one forgets the older ones, which would take them from another program using the bot.
  - Never send `allowed_updates`: Telegram remembers it as a setting of the bot.
- `POST /api/v1/orgs/{org}/integrations/telegram-bot/find-chats`, **admin only** (`RequireOrgAdmin`, like the writes: it returns the names of private chats). Same shape as `a2a/resolve-card` (`server/internal/handlers/integrations/a2a.go`):
  - Request `{ "settings": { "bot_token": "…" }, "integrationUid": "…" }`. An empty token means the stored one, when `integrationUid` names a `telegram-bot` integration of this org. Refuse any other type.
  - Response, always 200: `{ "success": true, "botUsername": "acme_alerts_bot", "chats": [{ "id": "-100200300", "type": "supergroup", "title": "Acme on-call" }] }`, or `{ "success": false, "code": "…", "error": "…" }`. `id` is a string: it goes straight into `chat_id`. `botUsername` comes from `getMe`.
  - `code` is one of the values of step 3, or `TELEGRAM_WEBHOOK_ACTIVE` on Telegram's 409: a bot with a webhook, or polled by another program, does not hand over its updates. Never remove that webhook.
  - Apply the integration type policy (`checkTypePolicy`), and build the client on the instance's base URL (`Telegram.ResolvedBaseURL()`), as the sender does.
  - Never log or return the token. Declare the route in `openapi.yaml`.

### 5. The form (`integration-form.tsx`, case `telegram-bot`)

- Replace the chat ID hint with the steps: open the bot in Telegram and send `/start`, or add it to the group or channel and post a message there, then click **Find my chat**. Keep the formats in one short line.
- **Find my chat** button (`telegram-find-chat`) under the field, disabled without a token, typed or stored. It works before the first save.
- Results in a list (`telegram-chat-list`), one button per chat (`telegram-chat-option`) with its title, type and ID. A click fills `chat_id`, and the form is then dirty like after typing.
- No chat found (`telegram-find-chat-empty`): say what to do, with a link to `https://t.me/<botUsername>`. On `TELEGRAM_WEBHOOK_ACTIVE`, say that the bot is used by another service, and to enter the ID by hand.
- All strings in the 12 locales (`wiki/conventions/dash0-translations.md`).

### 6. Docs

`web/docs/docs/configuration/notifications.md` and its French version (`web/docs/i18n/fr/`): use the button instead of the `getUpdates` URL, and add a troubleshooting table with the messages of step 3. State the version that introduces it. Add `telegram_chat_is_bot` to the troubleshooting table of `telegram.md`.

## Tests

- `server/internal/integrations/telegram/client_test.go`:
  - `TestSendMessage_TypedErrors`: the chat-is-a-bot answer gives `ErrChatIsBot` and not `ErrBotBlocked` (fails before the change); the "can't initiate conversation" answer gives `ErrChatNotFound`; a real "bot was blocked by the user" still gives `ErrBotBlocked` (control).
  - `TestContactDisabling`: true for `ErrChatIsBot`, still false for a transport error.
  - A closed server: the returned error and the captured log never contain the token, and the log contains the cause.
  - `RecentChats`: distinct chats in order, a chat the bot left is absent, and the request body has neither `offset` nor `allowed_updates`.
- `server/internal/handlers/integrations`, against a fake Bot API:
  - `TestIntegration` returns the right `code` for each row of the table, and none for an unclassified 400.
  - Find chats: typed token, stored token, no chat, 409, 401; a UID from another org is a 404, a UID of another type is refused, a non-admin member gets a 403 while an admin gets a 200 (control).
- `web/dash0/e2e/integrations.spec.ts`, with mocked responses: the `TELEGRAM_CHAT_IS_BOT` test shows the sentence and not the Go error; an unknown failure still shows `error`; picking a chat fills `ch-telegram-chat-id`; the empty and webhook states.
- `bun run test:unit` in `web/dash0` for the locales.

## To verify

- The exact wording Telegram returns for a bot's chat ID today, and for "can't initiate conversation", before choosing the fragments.
- That a `getUpdates` 409 has the same shape for an active webhook and for a concurrent poller.

## Open questions

1. **Build "Find my chat" now, or only the messages and the hint?** Recommended: now. The wrong IDs are the root of the failures, and the messages alone still leave the user to find the ID in a third-party bot or a raw JSON page. Trade-off: one more endpoint, which does not work for a bot that already has a webhook.
2. **Admins only, or every member?** Recommended: admins only. Only they can save the integration, and the list shows the names of people who wrote to the bot. Trade-off: none in practice.

## Closing the issue

This spec closes `fclairamb/solidping-business#226`. The implementing PR body **must** carry the line `Closes fclairamb/solidping-business#226`. When the spec is archived to `specs/done/`, verify that the issue is closed and, if not, close it by hand:

    gh issue close 226 --repo fclairamb/solidping-business --comment "Implemented by <PR or commit>; spec: <archived spec path>"
