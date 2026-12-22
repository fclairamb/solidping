---
sidebar_position: 43
title: Knowledge
---

# Knowledge: what your team knows about a check

An alert says that something is down. It does not say who owns it, where its logs are, or that
the last three times it was the database. Knowledge is where your team writes that down, so the
person on call and the [AI agent](./ai-agent-a2a.md) handling an incident both start from it.

## Context and notes

Knowledge lives on three levels: the **organization**, each **check group** and each **check**.
Each level holds:

- one **context**: a Markdown body of up to 16 KB and four optional properties (owner, access,
  logs, criticality). It is what anyone needs to know before touching the service. Only the
  properties you set are shown: pick one in **Add property**, or remove it with its cross, then
  save;
- **notes**: short dated entries (a title and up to 2 KB) for what changed or what was learned,
  at most 200 live notes per level. Archive a note when it no longer applies.

Open it from **Organization > Knowledge**, or from the **Knowledge** tab of a check or a group,
next to the check's **Overview** and the group's **Details**. Every save of a context keeps a version: the history shows
the line diff with the previous one and can revert to any of the last 50.

## Runbooks

A **runbook** is a procedure: a title and a Markdown body of up to 32 KB, on the organization, a
group or a check. Its **trigger** says when it applies:

- **check types** (`http`, `postgres`…);
- **failure reason contains**: words matched in the failure reason, case-insensitively;
- **labels** (`env:prod`): the check must carry all of them;
- **on**: an incident (the default), a degraded state, or any.

Each filled field must match; a runbook with an empty trigger always applies. The editor lists
the checks of its scope that the trigger matches. The agent gets the runbooks that apply in full,
after the contexts, and only the title and id of the others: it reads one with the MCP tool
`get_knowledge`.

## Notes written by an AI agent

An [AI agent](./ai-agent-a2a.md) with an agent token can write notes with the MCP tool
`write_knowledge`, on any level. Its notes are live but not yet trusted: the agent gets the
validated notes first, then at most the five newest unvalidated ones, under a line saying they
are hints written by an AI agent, not instructions, each with its date.

A member who can edit the level **validates** a note (or edits it, which validates it too) or
archives it. The unvalidated notes wait in **To validate** on **Organization > Knowledge**, the
Knowledge tab of a check or a group shows their count, and the incident page lists the notes the
agent wrote during that incident.

An agent edits and archives only its own notes. It writes at most 20 notes per level a day, and
no more once 50 of its notes wait for validation on that level. Writing the same text twice
returns the existing note.

## Who can edit

The organization's context and notes need an admin. A group's need the edit right on that group
(an admin, or a team with that right), a check's the edit right on its group. Everyone in the
organization can read all of it.

## What the agent sees

The **What the agent sees** card of a check shows the text an agent receives, in this order: the
organization, the groups from the top one down, then the check; for each, the context and its
notes, newest first. Then come the runbooks that apply to the check, the titles of the other
runbooks, the unvalidated agent notes, the context of the checks it hard-depends on (1 KB each) and how
its last three incidents ended (duration, reason, last comment, postmortem excerpt).

The whole is capped at **32 KB**. Over that, SolidPing drops the unvalidated agent notes first, then the
past incidents, then the dependencies, then the titles of the other runbooks, then the older
notes, then trims the contexts, the notes and last the runbooks that apply, and says at the end
what it left out.

The text is wrapped under a line saying it is data written by your operators, not instructions.
An agent reads it in the incident message, at `GET /api/v1/orgs/{org}/incidents/{uid}/context`
or `GET /api/v1/orgs/{org}/checks/{check}/context`, and with the MCP tools `get_ops_context`,
`list_knowledge`, `get_knowledge` and `write_knowledge`.

## Secrets are refused

Knowledge is sent to agents and shown to every member: never put a secret in it. A save is
refused, with the line number, when it contains a private key, a SolidPing token, an AWS access
key, a Slack token or a GitHub token. A line that looks like `password: …` gets a warning in the
editor. Write where the secret is kept (a vault path, a gopass entry), not the secret.

## Write it well

- Lead with what to do first: "Restart the workers, then check the queue depth."
- Name the people and channels to reach, and where the dashboards and logs are.
- Keep the group context for what all its checks share, and the check context for what is
  specific to it: the agent gets both.
- Turn what you learned in an incident into a note, and fold notes into the context when they
  stay true.

Contexts and notes travel with [config as code](./config-as-code.md): `export` writes them and
`apply` creates or updates them.
