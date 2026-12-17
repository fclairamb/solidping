---
sidebar_position: 42
title: Check templates
---

# Check templates

Since v0.71.0.

Write a check once, test that it works, then turn it into a **template**: a
copy that never runs and that you, or anyone in your organization, can create
checks from. A template is the way to share "monitor it like this": a
Keycloak login check is 20 lines of JavaScript nobody writes unless they can
copy them.

## What a template is

A template is a check of your organization that carries the reserved label
`solidping-template`. It:

- **never runs**: it is disabled and cannot be enabled, and "Run now" refuses
  it (`409 TEMPLATE_CANNOT_RUN`);
- **holds no secret**: passwords and tokens are emptied. A JavaScript check
  keeps the names of its `secrets` with empty values, so whoever uses the
  template knows which credentials the script expects;
- is **left out** of the checks list (open it with the **Templates** link above
  the list, or `GET /checks?template=true`), the dashboard counters, the
  `MaxChecks` quota and the check rate, status pages, dependencies, maintenance
  windows, status badges, monitoring coverage and uptime reports.

A template is addressed by **organization slug and check slug**:
`acme/keycloak-login`. Its page shows the address with a copy button.

## Make a template

Open the menu of a check (in the list or on its page) and pick **Save as
template…**. Give the template a name, a slug and a description (the
description is where you explain what to fill in), then save. The check itself
is not touched and keeps running.

Not copied: the secrets, the notification channels, and the runtime state.
Copied: the type, the config, the period, the regions, the group and the
labels. An internal check, a heartbeat or inbound email check (their config is
minted by the server) and a check with browser-sealed secrets cannot become a
template.

With the API:

```bash
curl -X POST https://solidping.io/api/v1/orgs/acme/checks/keycloak-login/template \
  -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"name": "Keycloak login", "slug": "keycloak-login-template"}'
```

## Create a check from a template

On the template's page, click **Create a check from this template**, or pick it
under **From a template** on the new-check page. The usual form opens,
prefilled: the type and the period come from the template, and the form marks
what you have to fill in: every secret the template expects, the target of the
check and, for a JavaScript check, the script's `env` parameters.

**Keep in sync with the template** (shown for a template of your own
organization) records that the check follows the template; otherwise the check
is a plain copy.

With the API, the body is the create body plus the template address. `config`
is merged over the template's config, so you only send what differs:

```bash
curl -X POST https://solidping.io/api/v1/orgs/acme/checks/from-template \
  -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{
    "template": "acme/keycloak-login-template",
    "name": "Keycloak login (prod)",
    "config": {"env": {"BASE_URL": "https://sso.acme.com"}, "secrets": {"PASSWORD": "…"}}
  }'
```

You must be a member of the template's organization. A template that does not
exist and one you cannot read both answer `404`.

## Where a check comes from

A check made from a template shows **From template acme/keycloak-login** on its
page, and carries three labels written by SolidPing:

| Label | Value |
| --- | --- |
| `solidping-template-linked` | the template address, on a check kept in sync |
| `solidping-template-source` | the template address, on a copy |
| `solidping-template-hash` | the hash of the template's type, config and period when the check was made |

Renaming the template, or the organization, updates these labels.

## Reserved labels

`solidping-template`, `solidping-template-linked`, `solidping-template-source`
and `solidping-template-hash` are written by the template endpoints only. A
create, an update, an upsert or the MCP tools that add, change or remove one
answer `400 VALIDATION_ERROR` naming the label; sending back the stored value,
as a `GET` then `PATCH` round trip does, is accepted. They are not offered as
label suggestions.

[Config as code](./config-as-code.md) never fails a document for them: `apply`
and `import` keep the stored reserved labels of an existing check, drop them
from a check they create, and say so in their warnings.
