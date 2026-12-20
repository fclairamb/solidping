---
model: opus
effort: high
---

# Knowledge, phase 4: remediation actions SolidPing runs itself (predefined HTTP calls)

Design and decision Q7: [`2026-12-11-10-ops-knowledge-and-agent-autonomy`](2026-12-11-10-ops-knowledge-and-agent-autonomy.md).
Needs phase 3 ([`2026-12-11-13-agent-autonomy-and-approvals`](2026-12-11-13-agent-autonomy-and-approvals.md)).

## Problem

The broker of phase 3 approves what an agent says it will do, but the agent runs it with its own
credentials, so the policy is declared, not enforced. Humans on call also have no one-click
remediation in SolidPing.

## Model

SolidPing implements one generic operation, an outbound HTTP call. What the call does lives on
the customer's side (a webhook daemon or script on the host, a CI workflow dispatch, a job runner,
a Kubernetes or cloud API, an ntfy topic a script listens on). SolidPing never runs commands on a
host and deported agents keep running checks only.

- Table `remediation_actions`: `uid`, `organization_uid`, `check_group_uid`, `check_uid` (as in
  phase 1), `name`,
  `slug`, `verb` (phase 3 list; risk class follows), `description`, `method`, `url_template`,
  `headers` (non-secret), `body_template`, `secret_headers` (sealed like check secrets, never
  returned by the API), `parameters` (list of `{name, values: [..]}`: enumerated only, no free
  text), `timeout_seconds` (default 30, max 120), `success_status` (default 2xx), timestamps.
- Templates use `{{param}}` placeholders, filled only from the enumerated values, JSON- or
  URL-escaped for where they appear. Validation refuses a placeholder that is not a declared
  parameter.
- Presets in the UI fill the template for common targets (generic webhook, CI workflow dispatch,
  Kubernetes rollout restart, ntfy publish). They are only templates; no target-specific code.
- Rights: creating or editing an action is admin only (it holds a credential and defines what
  may be run).

**Open before this phase is planned** (review 2026-12-20, decision A in the design document).
An HTTP call from the SolidPing server has two limits. A user with plain Linux hosts has to
install and secure a webhook daemon on each of them. And the hosted service cannot reach a
private address at all (the egress guard refuses it; self-hosted needs
`egress.allow_private_targets`). SolidPing already has what solves both: the SSH check type runs
a `command` on a host with sealed credentials, checks run from private-location agents inside
the customer's network, and tunnels exist. Recommended: an action is an **HTTP or SSH check
configuration run on demand** through that pipeline (the admin writes the command once, with
enumerated parameters; the agent still never sees a credential and never writes a command).
This would also be the only place where `command.run`-like work is enforced instead of declared.
It changes this spec's Model and Running sections; the rest stands.

## Running an action

- MCP `run_action` (scope `actions:request`) for agents; `POST
  /orgs/:org/incidents/:uid/actions/:slug/run` `{params}` for the dashboard; chat buttons.
- Through the broker: every MCP call, whoever holds the credential, and every REST call that is
  not an interactive session. Evaluated with the action's verb and `target` = action slug plus
  parameters. `allowed` runs at once; `pending` runs after approval; `denied` does not. Here the
  verb is the one the admin gave the action, not a label chosen by the agent.
- At once, recorded as approved by that person: only a person as phase 3 defines one (an
  interactive dashboard session or a linked chat identity) with edit rights on the check; admin
  for the two top risk classes. A personal access token never runs an action directly, or an
  agent holding one would skip the broker. The `never` list still applies to everyone.
- SolidPing makes the call through the egress guard (`ValidateSenderURL` and the guarded client,
  as the A2A and webhook senders), without following redirects (the secret headers must not
  travel to another host), records status and the first 4 KB of the response in the
  `action_requests` row, then runs the check on demand and sets `verified`.
- One run at a time per action and incident: a second call while one is in flight answers
  `CONFLICT`.
- Retries: none automatic (an action may not be idempotent). A network error marks `failed`.
- Events: the phase 3 `action.*` events, with `actionUid`.

## Surfaces

- Knowledge tab: an "Actions" section per scope, listing inherited actions; admin editor with a
  "Test" button that shows the resolved request without sending secrets, and a "Send test" that
  really calls it (admin, outside any incident, recorded as event `action.tested`).
- Incident page and chat incident messages: a button per action of the check's chain, with a
  parameter picker.
- Assembly (phase 1) lists the available actions with their verb, parameters and whether the
  policy allows, needs approval or denies them, so the agent prefers `run_action`.
- Docs: the page explains the model with a 10-line webhook script example, and that the agent
  never sees the credential.

## Tests

- Template validation: undeclared placeholder refused; a parameter value outside its list
  refused; escaping in JSON body and URL.
- Secrets never returned by GET and never in events or logs.
- Egress: private address refused with the default settings (and accepted with
  `egress.allow_private_targets`, the control); a redirect is not followed and marks `failed`.
- A personal access token with edit rights goes through the broker and does not run at once
  (positive control: the same user from a dashboard session does). A second concurrent run gets
  `CONFLICT`.
- Broker integration: allowed runs, pending runs only after approval, denied never calls (assert
  the test server got no request; positive control: allowed did).
- Human run with edit rights runs at once; a viewer without team rights gets 403.
- Response stored truncated; verification run recorded; timeout marks failed.
