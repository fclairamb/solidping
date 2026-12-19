---
model: opus
effort: high
---

# Knowledge, phase 4: remediation actions SolidPing runs itself (predefined HTTP calls)

Design and decision Q7: [`2026-12-11-01-ops-knowledge-and-agent-autonomy`](2026-12-11-01-ops-knowledge-and-agent-autonomy.md).
Needs phase 3 ([`2026-12-11-04-agent-autonomy-and-approvals`](2026-12-11-04-agent-autonomy-and-approvals.md)).

## Problem

The broker of phase 3 approves what an agent says it will do, but the agent runs it with its own
credentials, so the policy is declared, not enforced. Humans on call also have no one-click
remediation in SolidPing.

## Model

SolidPing implements one generic operation, an outbound HTTP call. What the call does lives on
the customer's side (a webhook daemon or script on the host, a CI workflow dispatch, a job runner,
a Kubernetes or cloud API, an ntfy topic a script listens on). SolidPing never runs commands on a
host and deported agents keep running checks only.

- Table `remediation_actions`: `uid`, `organization_uid`, `scope_type`, `scope_uid`, `name`,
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

## Running an action

- `POST /orgs/:org/incidents/:uid/actions/:slug/run` `{params}` (MCP `run_action`, scope
  `actions:request`; humans through the dashboard and chat buttons).
- For an agent: evaluated by the phase 3 broker with the action's verb and `target` = action
  slug plus parameters. `allowed` runs at once; `pending` runs after approval; `denied` does not.
- For a human with edit rights on the check: runs at once, recorded as approved by that human
  (the `never` list still applies to everyone).
- SolidPing makes the call through the egress guard (`ValidateSenderURL` and the guarded client,
  as the A2A and webhook senders), records status and the first 4 KB of the response in the
  `action_requests` row, then runs the check on demand and sets `verified`.
- Retries: none automatic (an action may not be idempotent). A network error marks `failed`.
- Events: the phase 3 `action.*` events, with `actionUid`.

## Surfaces

- Knowledge tab: an "Actions" section per scope, listing inherited actions; admin editor with a
  "Test" button that shows the resolved request without sending secrets, and a "Send test" that
  really calls it.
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
- Egress: private address refused; redirect to a private address refused.
- Broker integration: allowed runs, pending runs only after approval, denied never calls (assert
  the test server got no request; positive control: allowed did).
- Human run with edit rights runs at once; a viewer without team rights gets 403.
- Response stored truncated; verification run recorded; timeout marks failed.
