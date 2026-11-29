---
model: opus
effort: high
---

# Run the whole incident lifecycle from Slack: declare, update, resolve, post-mortem

GitHub Issue: https://github.com/fclairamb/solidping/issues/1120

## Source

Feature request by the maintainer (#1120): SolidPing delivers alerts to Slack but a team that
lives in Slack still has to open the dashboard to declare an incident, post an update, resolve
it and write the post-mortem. Asked for: Slack interactive actions to declare / acknowledge /
update / resolve an incident and draft a post-mortem, posting back to the channel, with the
same audit trail as the dashboard.

The report undersells what exists: acknowledge, "I'm unavailable", escalate and comment are
already interactive in Slack. What is missing is declare, resolve, a status update and the
post-mortem.

## Problem

What Slack can do today:

- Alert messages carry three buttons, built in `server/internal/notifications/slack.go:630`
  (`buildIncidentActionButtons`): `acknowledge_incident`, `unavailable_incident`,
  `escalate_incident`. They are dispatched in
  `server/internal/integrations/slack/interactions.go:93-104` and acknowledged through
  `incidents.Service.AcknowledgeIncidentFromSlack`
  (`server/internal/handlers/incidents/service.go:3238`), which records the Slack actor and
  `Via: slack` on the `incident.acknowledged` event: the audit trail already exists for ack.
- `/solidping` (`server/internal/integrations/slack/solidping_command.go:25-36`) knows `help`,
  `config`, `incidents` (only `list`, `mention_commands.go:311-317`), `checks`, `results`,
  `list`, `create`, `check` and `comment` (`comment_command.go:46`, comment fan-out from the
  2026-08-15 spec).

What is missing:

1. **No Resolve button or command.** The dashboard has `POST /orgs/:org/incidents/:uid/resolve`
   (`server/internal/app/server.go:1616`) backed by `ResolveIncident`
   (`service.go:4144`), whose request already has `Via` (`"web" | "slack" | "email"`,
   `service.go:4137`) but only an `ActorUID`, not the Slack identity fields the ack path takes.
   Slack never calls it.
2. **No way to declare an incident.** Incidents are only created by check failures:
   `models.Incident.CheckUID` is `notnull` (`server/internal/db/models/incident.go:89`), there
   is no create endpoint in the incidents routes (`server.go:1610-1620`), and a check-attached
   incident would be auto-resolved by the next successful result. A human-declared incident
   ("payments are slow, customers complain") has no model today.
3. **No status update.** `comment` posts an internal comment; the customer-facing update lives
   in `incidentpublications.Service.AppendUpdate`
   (`server/internal/handlers/incidentpublications/service.go:886`) and is dashboard-only.
4. **No post-mortem.** Nothing in the incident model stores one; the word only appears in
   comments (`models/event.go:76`, `incidentpublications/service.go:995`).

## Why a spec

- DB migration: declared incidents need `check_uid` nullable (or a declared-incident marker
  that auto-resolution skips) and a post-mortem needs storage.
- New API: a declare endpoint, a post-mortem endpoint, OpenAPI changes, new Slack actions and
  modals.
- Product decisions the issue doesn't settle (see open questions).
- Authorization scope: every Slack action must act as the linked SolidPing user with that
  user's role, not as the bot.
- Size: several subsystems (incidents, publications, notifications, Slack integration,
  frontend for the post-mortem).

## Proposal

### 1. Identity and permissions (all actions)

Every new action resolves the Slack user to a SolidPing user through the identity link
(`server/internal/identitylink/slack.go:64`, `DeclaredSlackIdentity`) and runs with that user's
org role. An unlinked Slack user or a role without the right gets an ephemeral refusal with a
link to connect their account, never a silent success. Events carry the SolidPing actor UID,
the Slack user ID/name and `via: slack`, like `incident.acknowledged` does today.

### 2. Resolve

- Add a `resolve_incident` button to `buildIncidentActionButtons`, shown once the incident is
  acknowledged (the ack reply already rewrites the message, `interactions.go:248+`).
- Clicking it opens a modal with an optional resolution note, then calls a new
  `ResolveIncidentFromSlack` (same shape as `AcknowledgeIncidentFromSlack`) that fills
  `ResolveIncidentRequest{Via: slack}` plus the Slack identity. The original message is
  updated to "Resolved by @x".
- `/solidping resolve [#N] [note]`: same path; without `#N`, the incident tied to the thread
  or channel, as `comment` resolves it.

### 3. Declare

- `/solidping declare` (and a global shortcut) opens a modal: title, severity, optional check
  or check group, description.
- New service method and `POST /api/v1/orgs/:org/incidents` (OpenAPI updated) creating an
  incident with `source = declared`: emits `incident.created` with the actor, runs the normal
  notification and escalation fan-out, posts the incident message in the invoking channel
  with the action buttons.
- Auto-resolution (`processCheckResult` and the resolve paths in `service.go`) must skip
  declared incidents: only a human resolves them.

### 4. Update

`/solidping update [#N] <text>` (and an "Post update" button opening a modal with a status
select: investigating / identified / monitoring) adds an incident comment through the existing
fan-out and, when the incident is published to a status page, appends a publication update via
`AppendUpdate`. The reply in the channel states where the update went.

### 5. Post-mortem

- Storage: a markdown post-mortem on the incident (see open question 2), with
  `postmortem_updated_at` / `postmortem_updated_by`.
- `/solidping postmortem [#N]` on a resolved incident drafts it from the event timeline
  (start, ack, escalations, comments, updates, resolution, duration, affected checks) with
  empty "Root cause", "Impact" and "Action items" sections, saves it, and posts a summary
  plus a dashboard link to the channel. A second call on an existing post-mortem posts the
  link instead of overwriting it.
- Dashboard: a "Post-mortem" tab on the incident page to read and edit it (`data-testid` on the
  editor and save button). Event `incident.postmortem_updated`.

### Tests

- Go: each Slack action (button, modal submit, command) with a linked admin, a linked
  read-only user (refused) and an unlinked user (refused); events carry `via: slack` and the
  actor.
- Go: a declared incident is not auto-resolved by a successful check result; a check incident
  still is.
- Go: migration test for the new columns on Postgres and SQLite.
- Go: the post-mortem draft from a fixture timeline (golden file).
- Playwright: the post-mortem tab renders and saves.

### Docs

`wiki/slack/README.md`: the new commands, buttons and required Slack scopes; the
`/solidping help` text; the app manifest if a new shortcut or scope is needed.

## Open questions

1. **Declared incidents without a check?** Recommended: make `check_uid` nullable and add an
   `incidents.source` column (`check` | `declared`), so "payments are slow" can be declared
   with no check. Trade-off: every reader of `incident.CheckUID` (notifications, rollups,
   publications, MCP tools) must handle the empty case, which is the bulk of the work.
   Cheaper alternative: declared incidents must pick a check or group (no nullable column, only
   `source`), at the cost of real use cases.
2. **Where does the post-mortem live?** Recommended: a `postmortem` text column on `incidents`
   (one per incident, markdown). Trade-off: no versioning or multi-author history; a separate
   `incident_postmortems` table would allow it but adds an entity and endpoints.
3. **Post-mortem draft: template or AI?** Recommended: a deterministic template from the
   timeline in this spec; an AI-written narrative (there is an AI path in
   `handlers/incidents/ai_repair.go`) can come later behind the org's AI budget. Trade-off:
   the template draft leaves root cause and impact for humans to write.

## Resolved open questions

1. Make `incidents.check_uid` nullable and add an `incidents.source` column (`check` | `declared`); every reader of `incident.CheckUID` handles the empty case. (autopilot: recommended answer)
2. Store the post-mortem as a `postmortem` markdown text column on `incidents`, one per incident. (autopilot: recommended answer)
3. Draft the post-mortem from a deterministic template built from the timeline; no AI narrative in this spec. (autopilot: recommended answer)

## Closing the issue

This spec closes #1120. The implementing PR body **must** carry a `Closes #1120` line so the
squash-merge closes it. When the spec is archived to `specs/done/`, verify the issue is closed
and, if the merge did not close it, close it by hand:

    gh issue close 1120 --comment "Implemented by <PR or commit>; spec: <archived spec path>"
