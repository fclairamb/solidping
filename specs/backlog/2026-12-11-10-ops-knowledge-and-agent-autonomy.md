---
status: design agreed (Florent, 2026-12-11), reviewed 2026-12-20; phases 1 and 2 are implemented (specs/done/2026/12), phases 3 and 4 wait here in specs/backlog for user feedback on the first two
---

# Ops knowledge shared by humans and AI agents, and how far an agent may act

Research: [`wiki/research/ai-ops-agents.md`](../../wiki/research/ai-ops-agents.md).

## Source

A self-hosting user (user `14be0e2d`, 2026-12-10) building his own monitoring tool described
what he wants for AIOps: **fields on each folder and test that store context**. Tests are grouped
by system and dependencies into nested folders; each folder describes everything relevant to it
("how this Linux host is configured", "how this network link is set up"). When a test fails, the
context of every folder above it and of the test is concatenated and handed to an AI agent to
investigate or remediate. He also wants an escalation workflow around it.

Florent (2026-12-11): ops people and agents must **share knowledge of the processes around the
hosts**, including **how far an agent may work on them on its own**, informed by what the rest of
the industry does.

## Problem

SolidPing already hands an incident to an AI agent (A2A, spec `2026-10-18-02`) and lets the agent
investigate through MCP (`diagnose_check`, `get_incident`, `list_results`, `triage_incident`
prompt). What the agent gets is *telemetry*, never *knowledge*:

- Nothing says what a check's target is, how it is set up, what depends on it, who owns it, where
  its logs are, what usually breaks and what fixes it. A check group has one `description` line;
  a check has one too. Each A2A integration has a single `instructions` text, the same for
  every incident it receives.
- Nothing says what the agent is **allowed** to do. "Investigate only, do not restart anything"
  lives in that one free-text field, the agent may ignore it, and a human cannot say "restarting
  the web workers is fine at night, never touch the database primary".
- When the agent learns something ("this alert is always the disk filling up, `logrotate -f`
  fixes it"), it can only leave an incident comment. The next incident starts from zero, and so
  does the next human on call.
- Nothing records that an agent did something to a host: there is no request, no approval, no
  outcome on the timeline, other than what the agent chooses to write in a comment.

The whole industry has converged on the same answer (see research): a small human-written
**context document per scope**, **runbooks and learned memory** per service, and an
**admin-written autonomy policy** naming the action and the resource, with one-click approval and
a full audit trail. SolidPing has the scaffolding for all of it (nested check groups, dependencies,
teams, escalation policies, events, incident timeline, MCP, A2A) and none of the three pieces.

## Goals

1. One place, per scope, where humans **and** agents read and write what is known about a host or
   service: context, runbooks, learned notes. Useful to a human on call with no AI at all.
2. The agent receives the **effective context** of a failing check automatically, assembled down
   the group tree (the user's "concatenate the folders" idea), within a size budget.
3. A declared **autonomy level** per scope, inherited down the tree, capped by an org ceiling,
   plus explicit **never** rules, that the agent reads and that SolidPing checks when the agent
   asks to act.
4. An **approval broker**: an agent asks before any non-read action; SolidPing answers allowed,
   needs approval (humans approve from the dashboard or a chat button), or denied.
5. A complete **audit trail** on the incident timeline and in the org event feed: who (human or
   agent) changed knowledge, requested, approved, ran which action, with what result.

## Non-goals

- SolidPing does not run commands an AI agent wrote. Deported agents stay claim/execute/submit
  check types only (their security model, `wiki/features/deported-agents.md`). The AI agent
  executes with its own tools and credentials, except the predefined actions of phase 4, which
  an admin writes and SolidPing runs through the check pipeline (decisions Q7 and A).
- No LLM inside SolidPing for this feature. The agent is external (A2A, MCP client). The existing
  in-server AI (js check repair) is unrelated.
- No vector search or RAG over external wikis in v1. Knowledge lives in SolidPing; import from
  git is an open question.
- Not a CMDB or a host inventory (see "Where knowledge attaches").

## Design

### 1. Where knowledge attaches

SolidPing has no "host" entity. The user's folders map directly onto **nested check groups**
(spec `2026-12-08-02`, 3 levels): `project > host or system > component`. Knowledge attaches to:

| Scope | Typical content |
|---|---|
| Organization | conventions, on-call habits, global never-rules, where things are documented |
| Check group (any depth) | the host / system / service: setup, dependencies, owners, access, runbooks |
| Check | what this probe really tests, known false positives, the specific fix |

Recommended: no new host entity in v1; a group *is* the host or system. Optional `kind` hint on
a group (`system`, `host`, `service`, `network`) only for display and for the agent's wording
(open question Q1).

Dependencies (`check_dependencies`) are used too: the effective context of a check includes the
context of the checks it hard-depends on, one hop, so "the API is down" brings "the database it
needs" into view.

### 2. What a knowledge entry is

One table, `knowledge_entries`, versioned:

- A scope: the org, one check group or one check (two nullable foreign keys in the table,
  `scopeType` + `scopeUid` in the API).
- `kind`:
  - `context`: free Markdown, **one per scope**. The "blueprint": what this is, how it is
    configured, what depends on it, owner, where the logs are, the *why*. Loaded in full.
  - `runbook`: a named procedure (title + Markdown steps). Optional **trigger**: check types,
    failure-reason substrings, labels, "on incident open" / "on degraded". Loaded only when it
    matches; otherwise listed by title so the agent can fetch it.
  - `note`: a learned fact, short ("happens on the 1st of the month when the backup runs"). Written
    by humans or agents.
- `status`: `active` or `archived`. An entry written by an agent is `active` at once but carries
  `validated_at` / `validated_by` empty until a human validates it (decision Q4): the agent and
  the preview show it as "unvalidated, written by an agent", and the Knowledge tab lists it in a
  review queue where a human validates, edits or archives it.
- `author_type` (`user`, `agent`) + `author_uid` (user, or the A2A integration / token).
- `body` capped (e.g. 16 KB for context, 32 KB for a runbook), `title`, timestamps, soft delete.
- `knowledge_entry_versions`: every edit keeps the previous body, author and time; revert = a new
  version. Same pattern as check versions.

Rights follow teams (spec `2026-12-08-03`): editing knowledge of a group or check needs
`Scope.CanEditGroup` / `Scope.CanEditIn` (`server/internal/teamaccess`); org knowledge needs
admin. A viewer reads it. Changing the
**autonomy policy** needs more (section 4).

Secrets: knowledge is plain text, visible to every reader and sent to an external agent. The
editor warns on anything that looks like one (`password:`), and the server refuses only formats
that cannot be prose (private keys, `pat_`, AWS keys). Credentials stay in sealed check config or
the agent's own vault.

### 3. Effective context (what the agent sees)

`GET /api/v1/orgs/:org/checks/:uid/context` (and `/incidents/:uid/context`) returns the assembled
context, also exposed as MCP tool `get_ops_context` and MCP resource
`solidping://orgs/{org}/checks/{uid}/context`, and embedded in the A2A message (text part, plus
`contextUrl` in the data part):

1. Autonomy summary: the effective level and the allow / never rules (section 4), first and in
   plain words so the agent cannot miss them.
2. Org context, then each ancestor group from the top, then the check's own group, then the check:
   `context` entries, with a heading naming the scope ("Group web-01 (host)").
3. Matching runbooks in full; other runbooks of the chain as a title list.
4. Active `note` entries of the chain, newest first; notes an agent wrote and no human validated
   come last, under their own "unverified" heading.
5. Context of hard dependencies (one hop), summarized to their `context` entry.
6. The last 3 resolved incidents of the check: duration, resolution comment, postmortem excerpt.

Budget: 32 KB total by default. Truncation drops in reverse order (6, 5, older notes, non-matching
runbooks) and says so in the output. The dashboard shows the same assembly as a **"What the agent
sees"** preview on the check page, so humans curate it knowingly.

### 4. Autonomy levels and policy

Levels, named by what the human does (as in the research):

| Level | Name | The agent may |
|---|---|---|
| 0 | `off` | nothing: no A2A handoff for checks in this scope |
| 1 | `investigate` | read (MCP read tools, its own read-only diagnostics), comment, propose notes |
| 2 | `propose` | also propose actions; humans run them (copy the command) |
| 3 | `approve` | run an action after a human approves it (one click) |
| 4 | `autonomous` | run **allowlisted** actions without approval, then report; anything else falls back to 3 |

Policy row per scope (`autonomy_policies`): `level`, `allow` (actions run without approval at
level 4), `never` (actions refused at every level), optional time window ("autonomous only
22:00-07:00 Europe/Paris"), `max_actions_per_incident` (default 3), and who may approve (role
floor `user`, or a team).

Inheritance: nearest scope wins for `level`, but **never exceeds the org ceiling**; `never` rules
**accumulate** down the tree (a child cannot lift a parent's never). Default for every org: ceiling
`approve`, level `investigate`. Raising a scope above `propose`, or raising the ceiling, is
**admin only** and recorded as an event (Q5).

Actions are a small vocabulary with a risk class, so rules stay readable and comparable:

| Risk | Examples (`verb`) |
|---|---|
| read | `diagnose` (always allowed from level 1) |
| reversible | `service.restart`, `cache.flush`, `job.rerun`, `scale.up` |
| disruptive | `deploy.rollback`, `host.reboot`, `failover`, `config.change` |
| destructive | `data.delete`, `disk.cleanup`, `firewall.change` (in `never` by default) |
| unrestricted | `command.run`: any command, written in full (in `never` by default; only a rule naming it covers it, no wildcard; without approval only at level `autonomous`) |

A rule is `verb` plus an optional target pattern (`service.restart:nginx`, `host.reboot:*`).
Free-form verbs are accepted and treated as `disruptive` (Q6). The class also decides who may
approve: an admin only for `destructive` and `unrestricted`.

### 5. Approval broker

`POST /api/v1/orgs/:org/incidents/:uid/action-requests` (MCP tool `request_action`):
`{verb, target, command, rationale, runbookUid?, expectedEffect}`. The server evaluates the policy
of the incident's check and answers immediately:

- `allowed`: level 4 and in `allow`, within the window and the per-incident cap. The agent runs it.
- `pending`: needs approval. Approvers are notified through the incident's channels with
  Approve / Deny buttons (dashboard incident page, Slack, Telegram, Discord, reusing the role-floor
  rules of the ack buttons). Expires after 15 min as `expired`.
- `denied`: matches `never`, or the level is below 3 (at level 2 the request is recorded as a
  proposal the human can run by hand).

The agent learns the decision without polling (Florent, 2026-12-19): its call is held until
the decision, within the server's request budget, and SolidPing also sends the decision as a new
A2A message in the same `contextId` (incident uid). It then reports
`POST .../action-requests/:id/result` `{status: succeeded|failed, output}` (output truncated,
escaped like a comment). After a success, SolidPing **verifies**: it runs the check on demand
(`run_check`) and adds the outcome to the timeline.

Rules: an approval must come from a person, which the server checks: an interactive dashboard
session or a linked chat identity. Never a personal access token, an MCP credential or an agent
credential, since an agent may be holding one. Requests, decisions and results are append-only.

The verb and target of a request are the agent's own description of what it will do; the broker
cannot check them against the command the agent then runs. Only phase 4 actions close that gap.
An admin may still let a self-run action through without approval (decision C); the rule editor
says what is being trusted, and every such run is announced on the incident's channels.

Enforcement is honest and documented: SolidPing cannot stop an agent that ignores the broker,
because it does not hold the host credentials. What it guarantees is that a compliant agent
cannot get a "yes" it should not, and that anything it reports is audited. Real enforcement needs
the action to run through SolidPing (Q7).

### 6. Agent identity

Today an agent uses a personal access token of a human (`mcp` / `mcp:read` scopes), so its writes
look like that human's. Add an **agent credential** (a service account bound to an A2A
integration, no login, no approval right) with scopes `mcp:read`, `knowledge:write`,
`actions:request`, valid on the MCP endpoint only, like every scoped credential today. Audit
shows "AI agent (A2A): <integration name>", as A2A comments already do. It is stored as a
service-account user per integration (decision B of the Review section).

### 7. Escalation

Escalation policies already accept a `connection` target, so an A2A agent can be a step today.
Add an optional **agent-first window** on a step: "page the agent; page the humans of the next
step after N minutes unless the agent resolved it or asked for approval" (PagerDuty's virtual
responder). An approval request always notifies humans immediately, whatever the window (Q8).

### 8. Audit

New event types, shown on the incident timeline and in the org event feed:
`knowledge.created/updated/archived/deleted/reverted/validated`, `autonomy.policy_changed`,
`action.requested`, `action.proposed`, `action.approved`, `action.denied`, `action.expired`,
`action.succeeded`, `action.failed`, `action.verified`, `action.tested`. Payload: actor type and
uid (with a new actor type `agent`), scope, verb, target, the policy rule that decided. Never a
knowledge body, never the command output beyond the truncated result.

### 9. Surfaces

- Dashboard: a **Knowledge** tab on the check group and check pages (context editor in Markdown,
  runbooks list, notes with an "unvalidated, by agent" review queue), an **Autonomy** card (level badge,
  inherited from where, allow / never lists), the "What the agent sees" preview, and approval
  cards on the incident page.
- MCP: `get_ops_context`, `list_knowledge`, `get_knowledge`, `write_knowledge` (an agent's note
  is active but unvalidated until a human validates it), `request_action`, `get_action_request`,
  `report_action_result`, `run_action`. No tool approves a request.
- REST + OpenAPI for all of it, for the dashboard and for people (agents use MCP); config as
  code: knowledge and policies exported and applied with the checks (`sp apply`, Terraform), so
  teams can keep runbooks in git.
- Docs: one page "AI agents: knowledge and autonomy", including the enforcement limit.

## Phasing

This document is the design. Each phase is its own spec and PR, in this order:

1. [`2026-12-11-11-knowledge-context`](../done/2026/12/2026-12-11-11-knowledge-context.md): Context and Notes on
   the org, groups and checks, the effective context, MCP and A2A, the "What the agent sees"
   preview. Valuable without any agent.
2. [`2026-12-11-12-runbooks-and-agent-notes`](../done/2026/12/2026-12-11-12-runbooks-and-agent-notes.md):
   runbooks with triggers, the agent token kind, agent notes with the validation queue.
3. [`2026-12-11-13-agent-autonomy-and-approvals`](2026-12-11-13-agent-autonomy-and-approvals.md):
   autonomy policy, approval broker, chat buttons, verification run, agent-first window.
4. [`2026-12-11-14-remediation-actions`](2026-12-11-14-remediation-actions.md): predefined SSH
   and HTTP actions SolidPing runs itself through the check pipeline, offered to agents and as
   buttons to humans.

Phases 1 and 2 are built first; phases 3 and 4 start after users have tried them (decision E).

## Review (2026-12-20)

The five specs were reread together and their claims checked against `main`.

Corrected in the specs:

- Numbering and placement: `2026-12-11-02` and `-03` were already taken in `specs/done/`, and
  everything in `specs/todos/` is implemented oldest first. The files are now `-10` to `-14`;
  only the phases to build now are in `specs/todos/`.
- Approval wait: 50 s by default would have been cut at 30 s by `server.max_request_duration`.
  The wait is capped under that budget. The per-token concurrency limit the spec leaned on does
  not exist; phase 3 defines its own.
- Agent credentials are MCP only: a scoped credential is refused on REST today.
- "A human session" is now defined (interactive session or linked chat identity). Before, a
  member's personal access token in an agent's hands could approve the agent's own request, or
  run a phase 4 action at once.
- Agent notes: shown apart and capped in the assembly, deduplicated, limited per scope, editable
  by their author only. They were a way to plant a lasting instruction for the next incident.
- Risk classes now decide who approves; read verbs have a rule; the default `never` list is
  the org row's starting content.
- Smaller: the secret check no longer refuses "password: see the vault"; versions are capped;
  one pending request per incident; no redirects on action calls; the A2A decision push needs
  new sender events; actor type `agent` needs the constraint widened; OpenAPI, locales and
  changelog are named; this document's sections 3, 5, 8 and 9 agree with the phase specs again.
- Storage of the scope: two nullable foreign keys in place of `scope_type` + `scope_uid`
  (decision D below).

Decided after the review:

- **A. How phase 4 executes** (Florent, 2026-12-20): through the check pipeline. An action is
  an SSH or HTTP check configuration run once, on demand, from a cloud region or a
  private-location agent. Not an HTTP call from the server, which needed a webhook daemon on
  every plain host and could not reach private networks from the hosted service. Phase 4 is
  rewritten that way.
- **B. Agent identity** (Florent, 2026-12-20): a service-account user per A2A integration,
  viewer role, no login, holding scoped tokens. Claims, membership, team rights and revocation
  are reused as they are. Details in phase 2.

- **C. Autonomous without approval** (Florent, 2026-12-20): kept for actions the agent runs
  itself too, not only for phase 4 actions. The verb of a self-run request stays a label the
  agent chose, so phase 3 makes that visible: a warning on the `allow` rule, the command
  required and shown on the timeline, and a "ran without approval" notice on the channels.

- **D. Scope columns**: two nullable foreign keys, applied in phase 1 on the review's
  recommendation; Florent was told and has not objected.
- **E. Order of delivery** (Florent, 2026-12-20): phases 1 and 2 first, then user feedback, then
  phase 3 in three PRs (policy, broker and dashboard; chat buttons; agent-first window), then
  phase 4.

## Decisions (Florent, 2026-12-11)

- **Q1**: a check group is the host or system. No host entity.
- **Q4**: agent notes do not wait for approval to be used, but human validation is wanted: they
  are active at once, marked unvalidated until a human validates them (section 2).
- **Q5**: only admins raise a scope above `propose` or raise the org ceiling, for now.
- **Q2**: the dashboard tab is "Knowledge"; entries are "Context", "Runbooks" and "Notes".
- **Q3**: context is Markdown plus a few optional typed fields the UI prompts for: owner, access
  method, log location, criticality.
- **Q6**: a fixed verb list with risk classes; any other verb is accepted and treated as
  `disruptive`.
- **Q8**: the agent-first window is optional per escalation step and off by default.
- **Q9**: no git sync in v1; knowledge goes through `sp apply` and Terraform. Revisit if asked.
- **Q10**: every plan gets everything for now, self-hosted and SaaS; no new entitlement field.
- **Q7**: yes, SolidPing runs predefined actions itself, as phase 4 (after the broker). First
  designed as HTTP calls from the server; since 2026-12-20 SSH or HTTP through the check
  pipeline (decision A of the Review section).
- **Wide scope** (2026-12-13): a class above destructive, `unrestricted`, with one verb,
  `command.run`, for any command on the host. Guardrails in the phase 3 spec.

## Open questions for Florent

- ~~Q1~~ answered. **Q1. Host entity.** Is "a check group is the host" enough, or do you want a first-class host
  (name, addresses, OS, owner) that checks and groups point to? Recommended: groups plus an
  optional `kind` hint; revisit if people ask.
- ~~Q2~~ answered. **Q2. Naming.** "Knowledge", "Runbooks", "Ops notes", "Context"? Recommended: tab "Knowledge",
  entries "Context", "Runbooks", "Notes".
- ~~Q3~~ answered. **Q3. Structure of context.** Pure Markdown, or a few typed fields too (owner, access method,
  log location, criticality)? Recommended: Markdown plus 3-4 optional fields the UI prompts for.
- ~~Q4~~ answered. **Q4. Agent writes.** Should agent notes land as `proposed` (human accepts) or `active` with a
  visible "by agent" badge and one-click revert? Recommended: `proposed` by default, per-org switch
  to auto-accept.
- ~~Q5~~ answered. **Q5. Who may raise autonomy.** Admin only above `propose`, or also a team with edit on the
  group? Recommended: admin only; teams can only lower it or add never rules.
- ~~Q6~~ answered. **Q6. Action vocabulary.** Fixed list of verbs with risk classes, or free-form with a risk
  chosen by the agent? Recommended: fixed list, free-form treated as disruptive.
- ~~Q7~~ answered. **Q7. Enforced execution.** Proposal: **actions** declared in SolidPing by humans, which
  SolidPing performs itself, so the policy is enforced instead of declared.
  - An action belongs to a scope (org, group, check): name, verb and risk class (section 4), and an
    outbound HTTP call: method, URL, headers, body template, secrets sealed like check secrets.
    The target is the customer's own automation: a script endpoint on the host, a CI workflow
    dispatch, a job runner, a Kubernetes or cloud API, the ntfy topic a script listens on.
  - Parameters are a fixed, typed list (`service: nginx|php-fpm`), never free text pasted into a
    command, so an agent cannot turn "restart" into anything else.
  - The agent calls `run_action` (MCP) or the REST twin. The policy is evaluated exactly as in the
    broker; if allowed or approved, SolidPing makes the call through the egress guard, records the
    response, then runs the check again to verify. The agent never holds the credential, so it
    cannot run the action without SolidPing, or run anything SolidPing does not offer.
  - Humans get the same actions as buttons on the incident page and in chat ("Restart nginx"),
    useful with no AI at all, and the runbook steps can point to them.
  - Not proposed: running commands through deported agents (they can only run checks, which is
    their security promise) or proxying other MCP servers through SolidPing (heavy, and every
    downstream tool would need its own risk class).
  - Fits after phase 3, as phase 4; the broker of section 5 stays for actions the agent runs with
    its own tools.
- ~~Q8~~ answered. **Q8. Agent-first paging.** Is delaying the human page while the agent works acceptable for
  your users, and what default (off, or 5 min)? Recommended: off by default.
- ~~Q9~~ answered. **Q9. Import from git.** Sync runbooks from a repo folder (one Markdown file per group slug)
  in addition to `sp apply`? Recommended: later, if asked.
- ~~Q10~~ answered. **Q10. Plans.** Free on self-hosted; on SaaS, which tier gets autonomy level 3-4 and the
  broker? (Billing entitlements would need a new field on both sides.)
