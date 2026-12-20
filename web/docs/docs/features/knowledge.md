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

- one **context**: four short fields (owner, access, logs, criticality) and a Markdown body of
  up to 16 KB. It is what anyone needs to know before touching the service;
- **notes**: short dated entries (a title and up to 2 KB) for what changed or what was learned,
  at most 200 live notes per level. Archive a note when it no longer applies.

Open it from **Organization > Knowledge**, or from the **Knowledge** tab of a check or a group,
next to the check's **Overview** and the group's **Details**. Every save of a context keeps a version: the history shows
the line diff with the previous one and can revert to any of the last 50.

## Who can edit

The organization's context and notes need an admin. A group's need the edit right on that group
(an admin, or a team with that right), a check's the edit right on its group. Everyone in the
organization can read all of it.

## What the agent sees

The **What the agent sees** card of a check shows the text an agent receives, in this order: the
organization, the groups from the top one down, then the check; for each, the context and its
notes, newest first. Then come the context of the checks it hard-depends on (1 KB each) and how
its last three incidents ended (duration, reason, last comment, postmortem excerpt).

The whole is capped at **32 KB**. Over that, SolidPing drops the past incidents first, then the
dependencies, then the older notes, then trims the contexts, and says at the end what it left out.

The text is wrapped under a line saying it is data written by your operators, not instructions.
An agent reads it in the incident message, at `GET /api/v1/orgs/{org}/incidents/{uid}/context`
or `GET /api/v1/orgs/{org}/checks/{check}/context`, and with the MCP tools `get_ops_context`,
`list_knowledge` and `write_knowledge`.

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
