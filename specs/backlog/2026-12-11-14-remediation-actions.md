---
model: opus
effort: high
---

# Knowledge, phase 4: remediation actions SolidPing runs itself, through the check pipeline

Design and decision Q7: [`2026-12-11-10-ops-knowledge-and-agent-autonomy`](2026-12-11-10-ops-knowledge-and-agent-autonomy.md).
Needs phase 3 ([`2026-12-11-13-agent-autonomy-and-approvals`](2026-12-11-13-agent-autonomy-and-approvals.md)).
Not to start before phase 3, which itself waits for the feedback on phases 1 and 2.

Out of the current [vision](../../VISION.md) (Florent, 2026-12-23): SolidPing reports, and the tools
plugged into it repair. Starting this phase requires changing the vision first.

## Problem

The broker of phase 3 approves what an agent says it will do, but the agent runs it with its own
credentials, so the policy is declared, not enforced. Humans on call also have no one-click
remediation in SolidPing.

## How an action runs (Florent, 2026-12-20)

An action is **a check configuration run once, on demand, where checks run**. It is not a call
made by the SolidPing server.

- SolidPing already runs an admin-written `command` on a host: the `ssh` check type, with a
  sealed password or private key, an expected exit code and an expected output. It already calls
  any HTTP endpoint: the `http` check type. Both run from a cloud region or from a
  private-location agent inside the customer's network, through tunnels if the check has one.
- So a plain Linux host needs nothing installed: an SSH account and a command. A private host is
  reached from the private region that already monitors it, on the hosted service as well.
- The first version of this spec had the server make an outbound HTTP call. That needed a webhook
  daemon on every host and could not reach a private network from the hosted service (the egress
  guard refuses private addresses).

What does not change: an AI agent never writes a command and never holds a credential. An admin
writes the command once; the agent picks an action and, at most, a value in a list. Deported
agents still execute check types only: an action job is the same work as a check run, with a
config an admin wrote.

## Model

- Table `remediation_actions`: `uid`, `organization_uid`, `check_group_uid`, `check_uid` (the
  scope, as in phase 1), `name`, `slug`, `verb` (phase 3 list; the risk class follows),
  `description`, `type` (`ssh` or `http` in this phase), `config` and its sealed secrets (the
  config schema, validation, secret fields and sealing of that check type, from the type
  registry), `region` (one region, cloud or private `@name`), `tunnel_check_uid` (optional, as
  on a check), `parameters` (list of `{name, values: [..]}`: enumerated only, no free text),
  timestamps.
- Success is what the check type calls success: exit code and expected output for `ssh`, status
  and assertions for `http`. The timeout is the type's.
- Parameters: `{{param}}` placeholders, only in fields that are not secret (`command`, `url`,
  `body`, header values). The server fills them before it queues the job, only from the
  enumerated values, shell-quoted in a `command`, JSON- or URL-escaped elsewhere. Validation
  refuses a placeholder that is not a declared parameter, and any placeholder in a secret field
  (a secret sealed to a private region cannot be read by the server anyway).
- `command.run` is not a verb an action can carry: an action has one fixed command. An admin who
  wants "any command" for an agent uses the phase 3 verb, with its guardrails.
- Presets in the editor fill the config for common cases (restart a systemd unit over SSH,
  generic webhook, CI workflow dispatch, Kubernetes rollout restart through its API). They are
  only configs; no target-specific code.
- Rights: creating or editing an action is admin only (it holds a credential and defines what
  may be run). On an org with private regions, the secrets are sealed in the browser to the
  region's agents, as for a check.

How the job is carried is to settle when this phase is planned. A job today belongs to a check
(`check_jobs`, `AgentJob.CheckUID`, the config read from the check row). Two ways:

1. the action owns a hidden check row that is never scheduled (regions, sealing and tunnels then
   work unchanged; every list, count, status page and the `maxChecks` entitlement must skip it);
2. the job table and the claim path learn a second owner, the action.

Whichever is chosen: an action run writes no row in `results`, opens or resolves no incident,
appears on no status page, counts in no quota, and an agent that predates the feature refuses it
cleanly instead of running it as a check.

## Running an action

- MCP `run_action` (scope `actions:request`) for agents; `POST
  /orgs/:org/incidents/:uid/actions/:slug/run` `{params}` for the dashboard; chat buttons.
- Through the broker: every MCP call, whoever holds the credential, and every REST call that is
  not an interactive session. Evaluated with the action's verb and `target` = action slug plus
  parameters. `allowed` runs at once; `pending` runs after approval; `denied` does not. Here the
  verb is the one the admin gave the action, not a label chosen by the agent, so this is the one
  place where an `allowed` answer is enforced.
- At once, recorded as approved by that person: only a person as phase 3 defines one (an
  interactive dashboard session or a linked chat identity) with edit rights on the check; admin
  for the two top risk classes. A personal access token never runs an action directly, or an
  agent holding one would skip the broker. The `never` list still applies to everyone.
- The run: one job in the action's region, sent with the express hint the "Run now" path uses
  (`server/internal/handlers/checkrunnow`), claimed by a cloud worker or by the org's agent. Its
  status and the first 4 KB of its output (the command's output for `ssh`, the response for
  `http`) go to the `action_requests` row. If nothing claims it within 60 s (no worker, agent
  offline), the request is `failed` with that reason.
- An `http` action does not follow redirects (the secret headers must not travel to another
  host). From a cloud region it obeys the egress rules of an `http` check.
- Then SolidPing runs the incident's check on demand and sets `verified`.
- One run at a time per action and incident: a second call while one is in flight answers
  `CONFLICT`.
- Retries: none automatic (an action may not be idempotent). A network error marks `failed`.
- Events: the phase 3 `action.*` events, with `actionUid`. Never the config, never a secret.

## Surfaces

- Knowledge tab: an "Actions" section per scope, listing inherited actions; admin editor (type,
  region, the type's own form, parameters) with a "Preview" that shows the resolved command or
  request without secrets, and a "Send test" that really runs it (admin, outside any incident,
  recorded as event `action.tested`).
- Incident page and chat incident messages: a button per action of the check's chain, with a
  parameter picker.
- Assembly (phase 1) lists the available actions with their verb, parameters and whether the
  policy allows, needs approval or denies them, so the agent prefers `run_action`. It never
  shows the command or the URL.
- Docs: the page explains the model with an SSH example (restart a service) and an HTTP one, and
  that the agent never sees the credential nor writes the command.

## Tests

- Validation: undeclared placeholder refused; placeholder in a secret field refused; a parameter
  value outside its list refused; shell quoting in a command (a value with a space and a quote
  stays one argument), escaping in a JSON body and a URL; `command.run` refused as an action
  verb.
- Secrets never returned by GET, never in events, logs or the assembly.
- SSH action against the test SSH server: the command runs once, its output is stored
  truncated, a non-zero exit marks `failed`.
- Private region: the job is claimed by the org's agent and by no cloud worker; with the agent
  offline the request fails after the claim timeout (positive control: online agent runs it).
- No side effect of a check: no `results` row, no incident opened by a failing action, not
  counted against `maxChecks`.
- HTTP action: a redirect is not followed and marks `failed`.
- Broker integration: allowed runs, pending runs only after approval, denied queues nothing
  (assert no job; positive control: allowed queued one).
- A personal access token with edit rights goes through the broker and does not run at once
  (positive control: the same user from a dashboard session does); a viewer without team rights
  gets 403. A second concurrent run gets `CONFLICT`.
- Verification run recorded.
