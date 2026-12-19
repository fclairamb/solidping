---
model: opus
effort: high
---

# Knowledge, phase 2: runbooks with triggers, agent identities, and agent notes to validate

Design and decisions: [`2026-12-11-01-ops-knowledge-and-agent-autonomy`](2026-12-11-01-ops-knowledge-and-agent-autonomy.md)
(sections 2, 3, 6). Needs phase 1 ([`2026-12-11-02-knowledge-context`](2026-12-11-02-knowledge-context.md)).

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

- New token kind `agent` on the existing personal/API token table (`server/internal/handlers/auth`):
  created by an admin, bound to an A2A integration (`integration_uid`), no login, no password,
  never a member. Display name "AI agent (A2A): <integration name>", as A2A comments already use.
- Scopes for it: `mcp:read`, `knowledge:write`. (`actions:request` arrives in phase 3.) Never
  `mcp` (full write).
- The A2A integration page gets "Create agent token": shows the token once and the MCP URL, so
  the agent's MCP client is set up with it. Revoking the integration revokes the token.
- Audit: every event and comment by such a token carries `actorType: agent` and the integration
  uid.

## Agent notes (decision Q4)

- An agent token can create notes (`write_knowledge` with `kind: note`, or REST) on any scope of
  its org. It cannot create or edit a context or a runbook, and cannot edit a human's entry.
- A note by an agent is `active` at once (the next incident uses it) with `validated_at` null.
  Assembly marks it: `(unvalidated, written by an AI agent on <date>)`.
- A human who can edit the scope validates it (sets `validated_at`, `validated_by`), edits it
  (which validates it), or archives it. Events `knowledge.validated`.
- Review queue: a "To validate" list on the org Knowledge page and a count badge on the group and
  check Knowledge tabs. Incident page: notes written during the incident are listed under the
  agent's comments with Validate / Archive buttons.
- Guardrails: 20 agent notes per scope per day (`RATE_LIMITED` beyond), same secret patterns as
  phase 1, 2 KB each.
- A2A message: one line telling the agent it may record a note with `write_knowledge` when it
  learned something reusable about the host or service.

## Tests

- Trigger matching: each key alone, combinations, empty trigger, a check outside the scope never
  matches (positive control: inside matches).
- Assembly: matching runbook in full, others as titles; budget order respected.
- Agent token: cannot log in, cannot call a write tool other than `write_knowledge`, cannot edit
  a context, a runbook or a human note; revoked with its integration.
- Agent note: active and marked unvalidated in the assembly; validated by an editor; a viewer
  without team rights cannot validate; rate limit at 21.
- Events carry `actorType: agent`.
