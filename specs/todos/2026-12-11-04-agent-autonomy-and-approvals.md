---
model: opus
effort: high
---

# Knowledge, phase 3: autonomy levels, the approval broker, and agent-first escalation

Design and decisions: [`2026-12-11-01-ops-knowledge-and-agent-autonomy`](2026-12-11-01-ops-knowledge-and-agent-autonomy.md)
(sections 4, 5, 7, 8). Needs phase 2 (agent tokens,
[`2026-12-11-03-runbooks-and-agent-notes`](2026-12-11-03-runbooks-and-agent-notes.md)).

## Problem

An agent reading the knowledge still decides alone what it may do on a host. Nobody can say
"restarting the web workers is fine, never touch the database primary", nobody approves, and
what the agent did is only known from its own comments.

## Autonomy policy

- Table `autonomy_policies`: `uid`, `organization_uid`, `scope_type` (`org`, `check_group`,
  `check`), `scope_uid`, `level` (`off`, `investigate`, `propose`, `approve`, `autonomous`),
  `ceiling` (org row only), `allow` (list of rules), `never` (list of rules), `window` (optional:
  days, from, to, time zone), `max_actions_per_incident` (default 3), `approver_team_uid`
  (optional), timestamps.
- A rule is `verb` or `verb:target-pattern` (`service.restart:nginx`, `host.reboot:*`). Verbs
  are the fixed list below (decision Q6); an unknown verb is valid and is `disruptive`.

| Risk | Verbs |
|---|---|
| read | `diagnose` |
| reversible | `service.restart`, `cache.flush`, `job.rerun`, `scale.up`, `scale.down` |
| disruptive | `deploy.rollback`, `host.reboot`, `failover`, `config.change`, `service.stop` |
| destructive | `data.delete`, `disk.cleanup`, `firewall.change`, `user.change` |
| unrestricted | `command.run` |

- `command.run` (Florent, 2026-12-13): any command on the target, written in full in the
  request's `command`. It is the escape hatch for what the verb list does not name, so it gets its
  own class above destructive and these guardrails:
  - Only a rule that names it covers it: `command.run` or `command.run:<target-pattern>`. A
    `*` verb pattern, or any other wildcard, never matches it.
  - `command` and `rationale` are required; the approval card and the timeline show the command
    verbatim.
  - It is allowed without approval only when the org ceiling and the scope level are both
    `autonomous`, the rule names it, and the request is inside the window. In every other case
    it is `pending`.
  - The `never` rules of the other verbs cannot read a free command (`rm -rf` is not
    `data.delete` to the broker). The UI says so next to the rule, and the docs too.
  - SolidPing records and approves it, but the agent runs it with its own access, as for every
    verb in this phase. Phase 4 actions never run free commands.
- Defaults when no row exists: ceiling `approve`, level `investigate`, `never` = every
  destructive verb and `command.run`.
- Effective policy of a check: nearest `level` up the chain (check, its group, ancestors, org),
  capped by the org ceiling; `never` is the union of the chain; `allow` is the nearest non-empty
  one; window and cap from the nearest row that sets them.
- Rights (decision Q5): only admins set a level above `propose`, set `allow` or the ceiling.
  Anyone who can edit the scope may lower its level or add `never` rules. Event
  `autonomy.policy_changed` with before and after.
- Level `off` on a scope stops the A2A handoff for its checks (the sender skips them and says so
  in the notification log).
- The effective policy is the first section of the assembled context (phase 1), in plain words:
  "You may: investigate, propose. You must ask before: anything else. Never: data.delete, ...".
- Dashboard: an Autonomy card on the group and check Knowledge tabs (badge, "inherited from",
  allow and never lists), an org page with the ceiling.

## Approval broker

- Table `action_requests`: `uid`, `organization_uid`, `incident_uid`, `check_uid`,
  `requested_by` (token uid, agent or user), `verb`, `target`, `command` (shown to humans, 2 KB),
  `rationale`, `runbook_uid`, `decision` (`allowed`, `pending`, `denied`), `rule` (what decided),
  `status` (`pending`, `approved`, `denied`, `expired`, `succeeded`, `failed`, `proposed`),
  `decided_by`, `decided_at`, `expires_at`, `result_output` (4 KB, escaped like a comment),
  `verified` (bool, null), timestamps. Append-only: status moves forward, never back.
- `POST /orgs/:org/incidents/:uid/action-requests` (scope `actions:request`; MCP
  `request_action`). Evaluation, in order:
  1. verb in `never` → `denied`;
  2. level `investigate` or `off` → `denied`; level `propose` → status `proposed` (a human may run
     it by hand; shown on the incident);
  3. over `max_actions_per_incident` → `denied`;
  4. level `autonomous`, rule in `allow`, inside the window → `allowed`;
  5. otherwise → `pending`, expires after 15 min.
- Pending requests notify the incident's channels with Approve / Deny: dashboard incident page,
  Slack, Telegram, Discord. Approvers: a human session with edit rights on the check (or member
  of `approver_team_uid`), with the same linked-identity role floor as the chat ack buttons
  (specs `2026-11-30-03`, `2026-12-01-09`). Never the requesting token, never an agent token.
- How the agent learns the decision (Florent, 2026-12-19: wait, do not make it poll):
  - The call waits. `request_action` (MCP) and `POST .../action-requests` take `waitSeconds`
    (default 50, max 110, 0 = return at once). A `pending` request holds the call until a
    human decides, the request expires, or the wait runs out, then returns the request as it
    stands. `GET .../action-requests/:id?waitSeconds=N` (MCP `get_action_request`) waits the
    same way, so an agent still `pending` calls it again in a loop: one call per decision, not one
    per poll. The cap stays under the usual 60 s and 120 s timeouts of MCP clients and proxies,
    since the MCP endpoint answers plain JSON (no SSE stream).
  - The wake is the event notifier the job runners already use (`jobsvc.GetJobWait`,
    `internal/notifier`, LISTEN/NOTIFY on Postgres, in-process on SQLite): approve, deny and
    expiry publish `action_request.decided` with the request uid, so a call held on another
    node returns at once. A missed signal costs at most a 5 s re-read of the row.
  - A held call counts against the token's concurrent-request limit (4 per agent token); over
    it, the call answers at once with the current status.
  - Push stays as well, for an agent that ended its turn: SolidPing sends the decision as an A2A
    message in the incident's context (`contextId` = incident uid), so the agent resumes there.
  - No WebSocket for agents: MCP and A2A clients speak HTTP, and a held HTTP call gives the same
    latency without a new protocol. The dashboard keeps its realtime WS.
- `POST .../action-requests/:id/result` `{status: succeeded|failed, output}` (MCP
  `report_action_result`), only by the requesting token, only once, only after `allowed` or
  `approved`.
- After `succeeded`, SolidPing runs the check on demand (same path as `run_check`) and sets
  `verified` from the result; the timeline shows it.
- Events: `action.requested`, `action.approved`, `action.denied`, `action.expired`,
  `action.proposed`, `action.succeeded`, `action.failed`, `action.verified`, on the incident
  timeline and the org event feed.
- Docs say it plainly: SolidPing cannot stop an agent that ignores the broker; it guarantees that
  a compliant agent gets no undue yes, and that every request and result is recorded.

## Agent-first window (decision Q8)

- Escalation steps get an optional `agent_first_seconds` (default null = off). When a step
  targets an A2A connection and the next step's delay is shorter than the window, the next step
  waits until the window ends, unless the incident is resolved first, or is paged at once when the
  agent files a `pending` request or reports `failed`.
- UI: a field on the escalation step, off by default, with the warning that humans are paged
  later.

## Tests

- Policy resolution: nearest level, ceiling cap, union of never (a child cannot lift a parent
  never), nearest allow, defaults with no rows.
- Rights: a team editor can lower a level and add never, cannot raise above propose (403);
  admin can.
- Broker: one test per evaluation branch; window boundary; per-incident cap; expiry job;
  approval by the requesting token or an agent token refused; chat approval by an unlinked user
  refused (positive control: linked editor approves); result accepted once, only after a yes;
  verification run recorded.
- Waiting: a held `request_action` returns within a second of an approval made on another
  notifier subscriber, returns `pending` when `waitSeconds` runs out, returns `expired` at
  expiry; `waitSeconds=0` returns at once; a fifth concurrent held call answers at once.
- Level off: no A2A send for the check (positive control: sibling check at investigate sends).
- Agent-first: human step delayed within the window, paged at once on a pending request,
  untouched when the window is off.
