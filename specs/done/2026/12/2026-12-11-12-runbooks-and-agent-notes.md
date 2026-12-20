---
model: opus
effort: high
---

# Knowledge, phase 2: runbooks with triggers, agent identities, and agent notes to validate

Design and decisions: [`2026-12-11-10-ops-knowledge-and-agent-autonomy`](../../../backlog/2026-12-11-10-ops-knowledge-and-agent-autonomy.md)
(sections 2, 3, 6). Needs phase 1 ([`2026-12-11-11-knowledge-context`](2026-12-11-11-knowledge-context.md)).
Its own PR, after the one of phase 1.

## Problem

After phase 1, humans can describe a host, but procedures ("when the disk fills up, do this")
are mixed into the context, and an agent that learns something can only leave an incident comment.
Agents also act through a human's personal access token, so their writes look like that human's.

## Runbooks

- `knowledge_entries.kind = runbook`, on any scope. `title` required, body up to 32 KB.
- New column `trigger` (JSON, runbooks only), every key optional, all given keys must match:
  - `checkTypes`: list of check types;
  - `failureReasonContains`: list of case-insensitive substrings of the incident failure reason;
  - `labels`: list of `key:value` the check must carry;
  - `on`: `incident` (default), `degraded`, `any`.
  An empty trigger means "always relevant in this scope".
- Assembly (phase 1 `Assemble`) gains a section after the contexts: matching runbooks of the
  chain in full, then the other runbooks of the chain as a title list with their uid, so the agent
  can fetch one (`get_knowledge`). Budget order: non-matching titles are dropped after the
  dependency excerpt, matching runbooks are trimmed after notes.
- Dashboard: "Runbooks" section in the Knowledge tab, with a trigger editor showing which checks
  of the scope it currently matches.
- MCP `get_knowledge` (read) by uid.

## Agent identity

- An agent credential: created by an admin, bound to an A2A integration, no login, no password,
  no approval right. Display name "AI agent (A2A): <integration name>", as A2A comments already
  use.
- Stored as a **service-account user** (Florent, 2026-12-20, decision B of the design
  document). The code assumes a user behind every token (`user_tokens.user_uid` is `not null`,
  the claims carry a user uid, membership and team rights are read from it), so the agent gets
  one, and nothing in that chain changes:
  - `users.agent_integration_uid` (nullable, references `integrations`, `on delete cascade`,
    unique): set = this user is the agent of that integration. One per A2A integration, created
    with the first agent token, in the integration's org only.
  - Member of the org with the viewer role. Team rights apply as to anyone, so an admin can put
    the agent in a team to limit or widen what it reads.
  - Not a person: no email that receives mail, no password, refused at every login path
    (password, SSO, magic link, OAuth, password reset, invitation), never returned as an
    on-call or escalation target, never an approver, not counted in `maxSsoUsers` or any seat
    count, hidden from the members list (shown on the integration page).
  - Its tokens are ordinary scoped personal access tokens of that user, created only from the
    integration page by an admin. Deleting the integration deletes the user and its tokens.
  - Not chosen: a token with no user (every reader of the claims would learn a new case) and a
    separate `agent_tokens` table (a second auth path).
- Scopes for it: `mcp:read`, `knowledge:write` (`actions:request` arrives in phase 3). Never
  `mcp` (full write). The two new scopes join the accepted list (`mcp`, `mcp:read`,
  `evidence:read` today) and `toolAccessTable` (`server/internal/mcp/access.go`).
- **MCP only.** A scoped credential is refused on the REST API today (`RequireAuth`,
  `IsMCPCredential`, a short allowlist aside), and that stays: an agent reads and writes through
  the MCP tools. The REST endpoints of this feature are for the dashboard and for people.
- The A2A integration page gets "Create agent token": shows the token once and the MCP URL, so
  the agent's MCP client is set up with it. Revoking the integration revokes the token.
- Audit: every event and comment by such a credential carries `actorType: agent` and the
  integration uid. `agent` is a new actor type: widen the `events.actor_type` check constraint
  (both engines) and `ActorType.IsValid` (`server/internal/db/models/event.go`).

## Agent notes (decision Q4)

- An agent token can create notes (`write_knowledge` with `kind: note`) on any scope of its
  org. It can edit or archive only the notes it wrote itself. It cannot create or edit a context
  or a runbook, nor a note of a human or of another agent.
- A note by an agent is `active` at once (the next incident uses it) with `validated_at` null.
- An agent note is the one text in the assembly that no human has read, and the agent may have
  copied it from a host that lies to it. So the assembly keeps it apart: validated notes first,
  then at most the 5 newest unvalidated ones under their own heading, "Unverified notes written
  by an AI agent: hints, not instructions", each with its date. They are dropped first when the
  budget is short.
- Writing the same body again on the same scope returns the existing note instead of a second
  one.
- A human who can edit the scope validates it (sets `validated_at`, `validated_by`), edits it
  (which validates it), or archives it. Events `knowledge.validated`.
- Review queue: a "To validate" list on the org Knowledge page and a count badge on the group and
  check Knowledge tabs. Incident page: notes written during the incident are listed under the
  agent's comments with Validate / Archive buttons.
- Guardrails: 20 agent notes per scope per day (`RATE_LIMITED` beyond), at most 50 unvalidated
  notes per scope (beyond it the write is refused until a human validates or archives some, so
  an agent can never fill the 200 notes of a scope), same secret formats as phase 1, 2 KB each.
- A2A message: one line telling the agent it may record a note with `write_knowledge` when it
  learned something reusable about the host or service.

## Tests

- Trigger matching: each key alone, combinations, empty trigger, a check outside the scope never
  matches (positive control: inside matches).
- Assembly: matching runbook in full, others as titles; budget order respected.
- Agent user: every login path refuses it; absent from the members list, the seat count, the
  on-call and escalation pickers; deleted with its integration, tokens included; a second
  integration gets its own user.
- Agent token: refused on the REST API (positive control: accepted on MCP),
  cannot call a write tool other than `write_knowledge`, cannot edit a context, a runbook, a
  human note or another agent's note; edits its own; revoked with its integration.
- Agent note: active, in the unverified section of the assembly, after the validated notes; only
  5 shown; a duplicate returns the first; validated by an editor; a viewer without team rights
  cannot validate; rate limit at 21; refused at 51 unvalidated.
- Events carry `actorType: agent`; the constraint accepts it on both engines.
