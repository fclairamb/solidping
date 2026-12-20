---
model: opus
effort: high
---

# Knowledge, phase 3: autonomy levels, the approval broker, and agent-first escalation

Design and decisions: [`2026-12-11-10-ops-knowledge-and-agent-autonomy`](2026-12-11-10-ops-knowledge-and-agent-autonomy.md)
(sections 4, 5, 7, 8). Needs phase 2 (agent tokens,
[`2026-12-11-12-runbooks-and-agent-notes`](../done/2026/12/2026-12-11-12-runbooks-and-agent-notes.md)).

Not to start yet (Florent, 2026-12-20): phases 1 and 2 ship first and users try them. When this
phase starts, it is three PRs, in this order: (1) the policy, the broker and the dashboard
approval; (2) the chat Approve / Deny buttons; (3) the agent-first window. Split this file into
three specs then.

## Problem

An agent reading the knowledge still decides alone what it may do on a host. Nobody can say
"restarting the web workers is fine, never touch the database primary", nobody approves, and
what the agent did is only known from its own comments.

## Autonomy policy

- Table `autonomy_policies`: `uid`, `organization_uid`, `check_group_uid` and `check_uid` (the
  two nullable foreign keys of phase 1; both null = the org row), `level` (`off`, `investigate`, `propose`, `approve`, `autonomous`),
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
  - It is allowed without approval only when the effective level is `autonomous` (which the
    ceiling must permit), an `allow` rule names it, and the request is inside the window. In
    every other case it is `pending`, and only an admin can approve it.
  - The `never` rules of the other verbs cannot read a free command (`rm -rf` is not
    `data.delete` to the broker). The UI says so next to the rule, and the docs too.
  - SolidPing records and approves it, but the agent runs it with its own access, as for every
    verb in this phase. A phase 4 action runs one command an admin wrote, never a free one.
- Defaults when no row exists: ceiling `approve`, level `investigate`, `never` = every
  destructive verb and `command.run`. They are the starting content of the org row, not a
  hidden layer: the org page shows them, and an admin who removes `command.run` from the org
  `never` list has really removed it. "A child cannot lift a parent's never" is about the rows
  as they stand.
- What the risk class changes (review 2026-12-20; before, it was only a label): a `pending`
  request of class `destructive` or `unrestricted` can be approved by an admin only; the other
  classes by the approvers below.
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
- MCP tool `request_action` (scope `actions:request`), the way in for an agent: agent
  credentials are MCP only (phase 2). `POST /orgs/:org/incidents/:uid/action-requests` is the
  same call for the dashboard and for people's tokens. Evaluation, in order:
  0. a `read` verb (`diagnose`) → `allowed` from level `investigate`, recorded, not counted in
     the cap. An agent does not have to ask before reading; this is for the trail;
  1. verb in `never` → `denied`;
  2. level `investigate` or `off` → `denied`; level `propose` → status `proposed` (a human may run
     it by hand; shown on the incident);
  3. over `max_actions_per_incident` → `denied`;
  4. level `autonomous`, rule in `allow`, inside the window → `allowed`;
  5. otherwise → `pending`, expires after 15 min.
- One `pending` request per incident at a time: a second one answers `CONFLICT` with the uid of
  the first, so an agent in a loop cannot flood the approvers' channels.
- The verb and the target are **what the agent says** it will do. Nothing ties them to the
  `command` it then runs with its own access, so an `allowed` answer trusts a label. The approval
  card therefore always shows `command` verbatim, above the verb.
- A self-run action may still be `allowed` without a human (Florent, 2026-12-20, decision C of
  the design document): an admin who sets a scope to `autonomous` and writes an `allow` rule
  accepts that trust. The product has to say what is being trusted, where the admin decides:
  - the `allow` editor states, next to each rule, "the agent declares this verb itself;
    SolidPing cannot check the command it runs", and offers the phase 4 action of the same verb
    when one exists;
  - an `allowed` self-run request still requires `command`, shown verbatim on the timeline at
    once, and is announced on the incident's channels as done without approval ("Ops agent ran
    `service.restart:nginx` without approval"), so a human sees it while it happens;
  - the assembled context tells the agent to prefer `run_action` when an action covers what it
    wants to do.
- Pending requests notify the incident's channels with Approve / Deny: dashboard incident page,
  Slack, Telegram, Discord. Approvers: a person with edit rights on the check (or member of
  `approver_team_uid`), admin only for the two top risk classes.
- "A person" has to be checked, since an agent may hold a member's personal access token. An
  approval is accepted from two places only:
  - an interactive dashboard session: claims with a `RefreshUID` (minted from a `refresh` row by
    a login), no scopes, not impersonated, not the demo user;
  - a chat button pressed by a linked identity, with the role floor of the chat ack buttons
    (specs `2026-11-30-03`, `2026-12-01-09`).
  A personal access token (scoped or not), an OAuth or MCP credential and an agent credential
  get `FORBIDDEN`, on REST and on MCP alike. There is no MCP tool to approve.
- How the agent learns the decision (Florent, 2026-12-19: wait, do not make it poll):
  - The call waits. `request_action` (MCP) and `POST .../action-requests` take `waitSeconds`
    (0 = return at once). A `pending` request holds the call until a human decides, the request
    expires, or the wait runs out, then returns the request as it stands.
    `GET .../action-requests/:id?waitSeconds=N` (MCP `get_action_request`) waits the same way,
    so an agent still `pending` calls it again in a loop: a few calls per decision, not one per
    second.
  - How long: every route but the two WebSockets is cut by `middleware.RequestTimeout` at
    `server.max_request_duration` (30 s by default, answer 504). The wait is therefore capped at
    that budget minus 5 s, so 25 s by default, and at 110 s whatever the budget (the usual 60 s
    and 120 s timeouts of MCP clients and proxies; the MCP endpoint answers plain JSON, no SSE
    stream). Default: the cap. The route is not exempted from the timeout: an operator who wants
    longer waits raises the budget.
  - The wake is the event notifier the job runners already use (`jobsvc.GetJobWait`,
    `internal/notifier`, LISTEN/NOTIFY on Postgres, in-process on SQLite): approve, deny and
    expiry publish `action_request.decided` with the request uid, so a call held on another
    node returns at once. A missed signal costs at most a 5 s re-read of the row.
  - Held calls need their own small guard, since the existing limiter counts per IP, not per
    token: at most 2 held calls per credential and 200 per node, in memory. Over it, the call
    answers at once with the current status.
  - Push stays as well, for an agent that ended its turn: SolidPing sends the decision as an A2A
    message in the incident's context (`contextId` = incident uid), so the agent resumes there.
    The A2A sender only handles five incident events today (`a2aHandlesEvent`): add
    `action.approved`, `action.denied` and `action.expired`, sent only to the integration the
    requesting credential belongs to, with the request and no knowledge text.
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
- Self-run `allowed`: the request without `command` is refused; the channels get the "without
  approval" notice (positive control: a `pending` request gets the approval card instead).
- Broker: one test per evaluation branch, the read verb included; window boundary;
  per-incident cap; a second pending request gets `CONFLICT`; expiry job; result accepted once,
  only after a yes; verification run recorded.
- Who approves: an agent credential, an unscoped personal access token of an admin, an MCP
  credential and an impersonated session are all refused (positive control: the same admin from
  a dashboard session approves); chat approval by an unlinked user refused (positive control:
  linked editor approves); a destructive request refused to a non-admin editor.
- Waiting: a held `request_action` returns within a second of an approval made on another
  notifier subscriber, returns `pending` when the wait runs out, returns `expired` at expiry;
  `waitSeconds=0` returns at once; a wait longer than the request budget is shortened and never
  ends in 504; a third concurrent held call of one credential answers at once.
- A2A: the decision is sent to the requesting integration only, in the incident's `contextId`.
- Level off: no A2A send for the check (positive control: sibling check at investigate sends).
- Agent-first: human step delayed within the window, paged at once on a pending request,
  untouched when the window is off.
