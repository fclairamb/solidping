---
model: opus
effort: high
---

# Knowledge, phase 1: Context and Notes on the org, groups and checks, and what the agent sees

Design and decisions: [`2026-12-11-10-ops-knowledge-and-agent-autonomy`](../../../backlog/2026-12-11-10-ops-knowledge-and-agent-autonomy.md)
(sections 1-3, 8, 9). This phase ships the knowledge humans write and the assembled context an
agent (or a human on call) reads. No runbooks, no agent writes, no autonomy yet.

## Problem

A check group (the host or system, decision Q1) and a check only carry a one-line `description`.
The A2A message (`server/internal/notifications/a2a.go`, `buildA2AMessage`) gives the agent the
incident facts and the one `instructions` text of that A2A integration. Nobody can write down how a host is set up,
who owns it or where its logs are, and the agent never learns it.

## Model

Migration, appended to the current unreleased migration of both engines
(`wiki/conventions/migrations.md`):

- `knowledge_entries`: `uid`, `organization_uid`, `check_group_uid` and `check_uid` (two
  nullable foreign keys, `on delete cascade`, at most one set, both null = the org scope),
  `kind` (`context`, `note`; `runbook` arrives in phase 2, keep the column a free text checked in
  Go), `title` (null for context), `body` (Markdown), `fields` (JSON, context only, see below),
  `status` (`active`, `archived`), `author_type` (`user` only in this phase), `author_uid`,
  `validated_at`, `validated_by` (unused until phase 2), `version` (int), `created_at`,
  `updated_at`, `deleted_at`.
  - Two foreign keys and not `scope_type` + `scope_uid` (review 2026-12-20): the database then
    refuses an entry pointing at nothing and removes the entries with their check or group. The
    API keeps `scopeType` / `scopeUid`, mapped in the service.
  - Unique: one live `context` per (org, group, check), with a partial unique index over the
    coalesced columns (both engines).
  - Indexes: on `check_group_uid`, on `check_uid`, on `(organization_uid, kind)`, live rows only.
- `knowledge_entry_versions`: `entry_uid`, `version`, `title`, `body`, `fields`, `author_type`,
  `author_uid`, `created_at`. Every update writes the previous state here. Revert = a new version
  with an old body. Only the 50 latest versions of an entry are kept.
- Soft-deleting a check or group soft-deletes its entries in the same transaction. Moving a check
  or group moves nothing: the entries follow the uid.

Context `fields` (decision Q3), all optional strings: `owner`, `access` (how to reach it: SSH
host, bastion, console), `logs` (where the logs are), `criticality` (`low`, `medium`, `high`,
`critical`).

Limits: context body 16 KB, note body 2 KB, 200 notes per scope.

Secrets, in two strengths, so that an honest sentence is never refused:

- Refused with `VALIDATION_ERROR` naming the line, only for formats that cannot be prose: PEM
  private key header, `pat_` / `spe_` followed by a token-length string, AWS access key id
  (`AKIA` + 16), `xox[bpa]-`, `ghp_` / `github_pat_`.
- Warned in the editor, never refused by the server: `password\s*[:=]`, `token\s*[:=]`,
  `secret\s*[:=]` ("password: see the vault" is a legitimate line).

## API

Under `/api/v1/orgs/:org`, camelCase, lists in `{ "data": [...] }`:

- `GET /knowledge?scopeType=&scopeUid=&kind=&status=`
- `POST /knowledge` `{scopeType, scopeUid, kind, title?, body, fields?}`
- `GET /knowledge/:uid`, `PATCH /knowledge/:uid`, `DELETE /knowledge/:uid`
- `GET /knowledge/:uid/versions`, `POST /knowledge/:uid/revert` `{version}`
- `GET /checks/:uid/context`, `GET /incidents/:uid/context`: the effective context (below), as
  `{markdown, budgetBytes, truncated: [..sections dropped..], sources: [{uid, scopeType,
  scopeUid, kind, title}]}`.

Every endpoint goes into `server/internal/app/openapi/openapi.yaml` (the docs reference and the
three SDKs are generated from it).

Rights (`server/internal/teamaccess`): read follows the read access of the scope. Write on a group
or check scope uses `Scope.CanEditGroup` / `CanEditIn` (a team with edit on the group or an
ancestor, or the user role and above). Write on the org scope needs admin. A viewer reads.

Events (`server/internal/db/models/event.go`): `knowledge.created`, `knowledge.updated`,
`knowledge.archived`, `knowledge.deleted`, `knowledge.reverted`, payload `{entryUid, scopeType,
scopeUid, kind, version}`, never the body.

## Effective context

One function, `knowledge.Assemble(ctx, orgUID, checkUID, incidentUID?) (Assembled, error)`, used
by the REST endpoints, MCP and A2A, so all three show the same text:

1. Org context, then each ancestor group from the top (`check_group_tree`), then the check's own
   group, then the check. Each under a heading naming the scope (`## Group web-01`), fields as a
   short list, then the body.
2. Active notes of the chain, newest first.
3. For each hard dependency parent of the check (`check_dependencies`, one hop): its group's and
   its own context, trimmed to the first 1 KB each.
4. The last 3 resolved incidents of the check: start, duration, failure reason, the last comment
   and the postmortem's first 500 characters.

Budget 32 KB. When over, drop in this order and list what was dropped in `truncated` and in a
final line of the Markdown: (4), (3), notes beyond the 10 newest, then trim the longest context
bodies. The org and check contexts are never dropped.

The assembled text is data written by org members: it is wrapped in a fence with a one-line
preamble ("Knowledge written by the operators of this organization") so the agent can tell it
from SolidPing's own instructions.

## MCP

`server/internal/mcp`, toolset `core`:

- `get_ops_context` (read): `checkUid` or `incidentUid`. Returns the Markdown and `sources`.
- `list_knowledge` (read): scope filters, as the REST list.
- `write_knowledge` (write, gated like other mutating tools by scope and role): create or update a
  context or note, for a human using an MCP client. Agent identities arrive in phase 2.
- Resource `solidping://orgs/{org}/checks/{uid}/context`.

## A2A

In `buildA2AMessage`, after the incident facts and before the MCP hint, add the effective context
of the incident (same budget), and `contextUrl` (the REST endpoint) in the data part. The
integration's own `instructions` setting stays and comes first. If assembling fails, send the
message without it and log a warning: knowledge must never block an incident handoff.

Only the messages that open a handoff carry the text (incident created and reopened). The other
events the sender handles (`a2aHandlesEvent`: resolved, acknowledged, unacknowledged) carry
`contextUrl` only: the agent already has the text in that `contextId`.

## Dashboard (`web/dash0`)

Read `/d/orgs/default/design-reference` first; reuse its primitives.

- A **Knowledge** tab (decision Q2) on the check group page and the check page, and an org page
  under settings:
  - "Context": the four fields, then a Markdown editor with preview. Saving creates a version.
    History drawer with diff and revert.
  - "Notes": a list (author, date), add, edit, archive.
  - Read-only when the member cannot edit, with the reason.
- "What the agent sees" on the check page Knowledge tab: renders `GET /checks/:uid/context`,
  shows the byte count against the budget and the dropped sections.
- Editing stays on the page (it is a tab, not a modal), mobile layout included.
- Every string in the five locales (`web/dash0/src/locales`: en, fr, de, es, zh); the locale
  parity test must stay green.

## Config as code

Export and `sp apply` carry the context and the notes of each group and check
(`server/internal/handlers/manifestapply`): a `knowledge` block per check and per group,
upserted by (scope, kind, title). Terraform follows in the provider repo.

## Docs

`web/docs`: one page "Knowledge" (what to write, the budget, secrets refused, how agents read
it), and a paragraph in the A2A page. One `CHANGELOG.md` entry (`wiki/conventions/changelog.md`).

## Tests

- Model and service: one live context per scope; versions on update; revert; soft delete with
  the scope; hard delete of a group removes its entries; an entry with both scope columns set
  refused; the 51st version drops the oldest; secret formats refused (one case per format) and
  a body with "password: see the vault" accepted (positive control).
- Rights: viewer in a team with edit on the parent group edits a sub-group's context; viewer
  without it gets 403; org context needs admin; MCP `write_knowledge` with `mcp:read` refused.
- Assembly: order org > groups top-down > check; notes newest first; dependency excerpt; the
  budget drops sections in the stated order and lists them; org and check contexts never
  dropped; empty knowledge gives an empty Markdown and no error.
- A2A: the created and reopened messages carry the context and `contextUrl`, the resolved one
  only `contextUrl`; an assembly error still sends the message (positive control: same incident
  with knowledge carries it).
- Events written for each mutation, without the body.
- Playwright: edit a group context, see it in the check's "What the agent sees".
