# Slack app manifests

The SolidPing Slack app is configured from these manifests (paste into the
Slack app config UI, or manage via the App Manifest API):

- [`manifest-prod.json`](manifest-prod.json) — production app, on the public
  `solidping.io` host.
- [`manifest-dev.json`](manifest-dev.json) — template for a second, development
  app. Its URLs use the placeholder host `app.dev.example.com`: replace it with
  wherever your dev instance is reachable before pasting. **A Slack app holds
  one set of request URLs**, so dev needs its own app — it cannot share the
  production one.

## Slash commands

The manifests register a single command, `/solidping`, routed to
`/api/v1/integrations/slack/command` and dispatched by
`slack.DispatchCommand` — the transport-agnostic entry point, so HTTP and
Socket Mode behave identically. `handleSolidpingCommand`
(`server/internal/integrations/slack/solidping_command.go`) reuses the
`@solidping` app_mention parser and router, adapted to answer **ephemerally**
(spec `2026-08-29-02`) instead of posting in-channel:

- `/solidping check <url>` — creates an HTTP check (in-channel confirmation,
  same as the retired standalone `/check`).
- `/solidping comment [#42] <text>` — appends an incident comment, ephemeral
  (spec `2026-08-15-08`).
- `/solidping list` / `/solidping create <url>` — aliases for `checks list` /
  `checks add`.
- `/solidping config`, `/solidping incidents`, `/solidping help` — same
  subcommands `@solidping` already supported.
- `/solidping declare`, `resolve`, `update`, `postmortem` — the incident
  lifecycle, see below.

**`/check` and `/comment` as standalone commands are retired.** `DispatchCommand`
keeps a `case "/check"` / `case "/comment"` arm that answers with an ephemeral
"this command moved to `/solidping check`" notice and performs no action — kept
only because a workspace that installed the old manifest keeps those commands
registered with Slack until it re-authorizes. Both are gone from the manifests,
so a fresh install never sees them.

A slash command's payload does **not** carry `thread_ts`, which is why
`/solidping comment` resolves its incident from the channel (explicit `#42` →
the single active tracked incident in the channel → an ephemeral error listing
the candidates) rather than from the thread it was typed in. Comment creation
itself does NOT suppress the origin workspace on fan-out: the command's
ephemeral reply is invisible to the rest of the channel, so the channel that
asked for the comment must still receive the resulting notification.

## Incident lifecycle from Slack (spec 2026-11-29-04)

A team can run a whole incident from Slack, with the same audit trail as the
dashboard (`server/internal/integrations/slack/lifecycle.go`):

| Action | Command | Button / shortcut |
|---|---|---|
| Declare | `/solidping declare [title]` opens a form (title, severity, optional check or group slug, description) | **Declare an incident** global shortcut (`declare_incident`) |
| Acknowledge | — | **Acknowledge** on the alert |
| Status update | `/solidping update [#N] [investigating\|identified\|monitoring] <text>` | **Post update** on every incident message (status select + text) |
| Resolve | `/solidping resolve [#N] [note]` | **Resolve**, shown once the incident is acknowledged (optional note) |
| Post-mortem | `/solidping postmortem [#N]` on a resolved incident | — |

- **Identity.** Every one of these acts as the SolidPing user the Slack
  account is linked to, with that user's org role: the admin's member mapping
  on the integration first, then the member's own `slack_user` contact or Slack
  sign-in in that workspace (`identitylink.SlackUserToMember`). An unlinked
  Slack user, or a member below the `user` role, gets an ephemeral refusal
  with a link to Account → Notifications; nothing is written. Events carry the
  SolidPing actor, `slack_user_id` / `slack_username` and `via: slack`.
- **Declared incidents** have `source = declared` and may name no check. The
  check pipeline never matches, bumps or auto-resolves them: only a human
  resolves one. Without a check they page the org's default channels. The
  incident message is posted in the channel the declaration came from (the
  workspace's default channel for the shortcut) before any notification runs,
  so the Slack sender threads under it instead of posting it twice.
- **Updates** become an incident comment (`Update (<status>): <text>`) through
  the comment fan-out, and a narrative update on every status page the incident
  is published to. The reply says where it went.
- **Post-mortems** are drafted from the timeline (started, acknowledged,
  escalations, comments, updates, resolution, duration, affected check) with
  empty Root cause, Impact and Action items sections, then posted to the
  channel with a dashboard link. A second call links the existing one instead
  of overwriting it. The dashboard's incident page has a **Post-mortem** tab to
  read and edit it.

Without `#N`, resolve and update pick the single active incident tracked in the
channel, as `comment` does; postmortem picks the most recently resolved one.

**Scopes.** No new scope: modals use `views.open` with the interaction's
trigger id, which needs none beyond the existing `commands` and `chat:write`.
The new global shortcut is a manifest change, so an existing workspace sees it
after it re-installs the app from the updated manifest.

## Inbound thread replies → incident comments

Incident comments (spec `2026-07-17-04`) ingest Slack thread replies posted
under the bot's incident message and record them on the incident timeline.

**Default since spec `2026-08-15-08`: this is OFF.** Each integration carries
`settings.comment_ingestion`:

| Value | Behavior |
|---|---|
| `explicit` (default; also the meaning of an absent key) | Plain thread replies are ignored; only `/solidping comment` creates a comment. |
| `all` | Every human thread reply under a tracked incident thread is ingested — the pre-2026-08-15 behavior. |

The mode is read per inbound message via `GetConnectionByTeamID` and **fails
closed**: an unreadable connection or unparseable settings are treated as
`explicit`, because guessing the other way writes private triage chatter into a
permanent, fanned-out incident timeline.

The scopes below are still required for `all` mode:

- **Bot events:** `message.channels` (public channels) and `message.groups`
  (private channels), in addition to the existing `message.im`.
- **Bot scopes:** `channels:history` and `groups:history`.

Only thread replies under a tracked incident thread become comments; the bot's
own posts, message edits/deletes, and replies in unrelated threads are ignored.

> **Re-authorization required.** Adding scopes to the manifest does not grant
> them to workspaces that installed an earlier version. Every existing install
> must re-authorize (re-run the OAuth install flow) before its thread replies
> are captured — Slack will not deliver `message.*` events, and history reads
> will 403, until the workspace re-consents to the new scopes.

## Direct messages → the support inbox (spec 2026-08-22-02)

A DM to the bot (`channel_type: "im"`) is captured in the instance support
inbox rather than dropped. It is handled **before** the thread-reply gate in
`handleMessage`, because a DM's first message has no `thread_ts` and would
otherwise be discarded by it. Channel and group traffic is untouched.

- **Bot event:** `message.im` — already in both manifests.
- **Bot scope:** `im:history` — already in both manifests, but until this spec
  it was **missing from `slackBotScopes` in `service.go`**, which is what the
  authorize URL actually requests. The manifests were never the blocker; the
  install request was.

> **Re-authorization required, again.** Slack does not grant new scopes to
> existing installs. Every already-connected workspace must re-run the OAuth
> install before its DMs reach the inbox. This was accepted deliberately when
> the spec's open question was resolved, on the condition that the state
> degrades cleanly and visibly rather than looking like an empty inbox:
>
> - `models.SlackSettings.DMCaptureAvailable()` reads the stored grant;
> - the dash0 integration page shows a "Direct messages are not being captured"
>   banner with a **Reinstall Slack app** button;
> - `Service.ReportDMCapability` logs one WARN at boot with the count and
>   publishes `solidping_support_dm_unavailable{channel="slack"}`.
>
> Nothing errors and nothing spams the logs while a workspace has not
> reinstalled — the DMs simply never arrive, which is why the three signals
> above exist.
