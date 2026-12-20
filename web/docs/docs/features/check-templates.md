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

On the template's page, click **Create a check from this template**, or open
**From a template** above the form on the new-check page and pick it. The usual form opens,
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
| `solidping-template-source` | the template address, on a copy (see [Share a template](#share-a-template) for a template from a URL or a document) |
| `solidping-template-hash` | the hash of the template's type, config and period when the check was made |

Renaming the template, or the organization, updates these labels.

## Keep checks in sync

A check created with **Keep in sync with the template** is a **linked** check.
When you change the template, you can bring every linked check up to date in
one action, without losing what each check set for itself.

A template owns its **type**, **config** and **period**. Everything else
belongs to each check and is never touched by an update: name, slug,
description, labels, group, regions, enabled, thresholds, notification
channels, dependencies and every secret.

### Linked checks

The template's page has a **Linked checks** section: how many checks follow
the template, how many are **behind** (the template changed since they were
last updated from it), and the list. A linked check in an organization you
are not a member of is only counted ("and 4 in organizations you cannot see").

A linked check shows **Linked to template acme/keycloak-login** on its page,
with its state: up to date, behind, or template deleted.

### Update linked checks

**Update linked checks** on the template's page shows the plan first: per
check, the changes it would get and its conflicts. Tick the checks to update,
then click **Update**. Each check is updated like an edit of its own
(validation, version history with the reason `updated from template
acme/keycloak-login`); a check whose new config is invalid is reported and the
others still apply. Running it again is safe: a check already up to date is
left alone. Nothing is updated automatically when you save a template.

For each config field, SolidPing compares three versions: the template as it
was when the check was last updated from it, the template now, and the check
now.

- The template did not change the field: the check keeps its value.
- The template changed it and the check did not: the check takes the
  template's new value. A field the template removed is removed, a field it
  added is added.
- Both changed it to the same value: nothing to do.
- Both changed it to different values: the check keeps its own value, and the
  plan reports a **conflict** on that field.

Objects (the `env` of a JavaScript check, headers) are compared field by
field; lists are compared as a whole. Secrets are never part of it. This is
what keeps each check's own target and `env` values: you changed them from the
template's example values, so they are yours.

When the template version a check was last updated from cannot be found any
more (the history keeps the last 100 versions), the check **needs review**:
the plan shows the plain difference, and the check is only updated when you
tick it. It then takes the template's value on every field except its target
fields (the ones its type declares, such as `brokers` for Kafka or `host`,
`port` and `database` for PostgreSQL, plus its tunnel), its secrets and, for a
JavaScript check, the `env` entries it already has.

You need the right to edit the template, and the right to edit each check in
its own organization: the others are skipped.

The type of a template cannot change once checks are linked to it
(`409 TEMPLATE_HAS_LINKED_CHECKS`).

### An agency example

The agency `acme` keeps its templates in its own organization and one
organization per customer. It writes a Keycloak login check for `acmetech`,
saves it as the template `acme/keycloak-login`, and creates the same check,
linked, for every customer, each with its own `BASE_URL` and password. When
Keycloak changes its login page, `acme` fixes the script in the template,
reviews the plan and updates every customer's check at once: the script
changes everywhere, each `BASE_URL` stays.

### Detach a check

**Detach** on a linked check's page turns it into a plain copy: it stops
following the template, and no update reaches it any more. Its label
`solidping-template-linked` becomes `solidping-template-source`. To link it
again, create a new check from the template.

### With the API

```bash
# The linked checks and their state
curl https://solidping.io/api/v1/orgs/acme/checks/keycloak-login/template/linked \
  -H "Authorization: Bearer $TOKEN"

# The plan, without writing anything
curl -X POST "https://solidping.io/api/v1/orgs/acme/checks/keycloak-login/template/propagate?dryRun=true" \
  -H "Authorization: Bearer $TOKEN"

# Update every check whose action is "update" (or list them in checkUids)
curl -X POST https://solidping.io/api/v1/orgs/acme/checks/keycloak-login/template/propagate \
  -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" -d '{}'

# Detach a linked check
curl -X DELETE https://solidping.io/api/v1/orgs/acmetech/checks/keycloak-login-prod/template-link \
  -H "Authorization: Bearer $TOKEN"
```

Each check of the plan has an `action`: `update`, `none` (up to date),
`needsReview`, or `skipped` with a `reason` (`noAccess`, `notSelected`). After
an update it is `updated` or `failed` (with the validation `error`).

## Share a template

A template is private to its organization until an admin shares it. Sharing
is always **by copy**: a check made from a shared template records where it
came from and never follows it.

### Visibility

| Visibility | Who can read the template |
| --- | --- |
| `private` | the members of its organization (the default) |
| `link` | anyone who has its address, without signing in. Listed nowhere |
| `listed` | as `link`, and returned by the public list of the instance |

On the template's page, **Share** shows the choice. Before `link` or `listed`
is saved, the page shows **exactly what becomes readable**: the whole
document, which for a JavaScript check is the whole script and every `env`
value. Secrets are never in it.

- `private` and `link` are set by an organization admin; `listed` by a super
  admin only, so the list of an instance stays its operator's to curate.
- A JavaScript template that expects secrets is only `listed` when it
  declares the hosts its script may contact
  ([`allowedHosts`](/features/javascript-checks#allowed-hosts)); `link` does not
  require it, but the review step of the reader warns when the list is
  missing and asks them to confirm.
- Each change is recorded as a `check.template_visibility_changed` event, with
  the old and the new value.
- Going back to `private` takes effect at once. It does not recall the copies
  already made.

What becomes readable is the template as an
[export document](/features/config-as-code) holding that one check, `secrets:
stripped`, plus a `template` object (address, hash, name, description,
expected secrets). The check in it has no labels, group, regions, placement,
channels or dependencies, and nothing names the organization but its slug.

### The share link

Once shared, the page gives the address
`https://<this instance>/d/add?template=acme/keycloak-login`, with a copy
button, and a Markdown and an HTML snippet of an "Add to SolidPing" link for a
README.

Whoever opens it sees the template's name, description and type, and chooses:

1. **Add to this instance**: sign in or register, pick the organization, and
   review the prefilled form.
2. **Add to my own SolidPing**: type the address of your instance (`https://`,
   or `http://` for a private or loopback address). The browser goes to
   `<your instance>/d/add?template=<the address of the template document>`,
   and your instance does the rest. This is how a link that points to
   solidping.io reaches a self-hosted reader, as Home Assistant does: your
   instance never has to be reachable from the internet.

### Without a public instance: a file

**Download JSON**, on the template's page, saves the same document as
`<slug>.template.json`, whatever the visibility. Put it anywhere that serves it
over `https` (a git repository, a gist, an internal web server): its address is
a template address for **From a URL** on any instance.

### From a URL, or a pasted document

On the new-check page, **From a URL** (above the form) takes the address of a template
document, or the document itself pasted (JSON or YAML) for an instance with no
outbound access. The server fetches the address itself: `https` only, the host
checked by the [egress policy](/configuration/egress-policy) before the
request and on every redirect (three at most), 10 seconds, 256 KiB, and exactly
one check. Fields it does not know are refused, never dropped.

Nothing is created before you save the form. A template that does not belong to
your organization opens with a **review step**: where it comes from, "Copied
once: later changes to the template do not reach this check", and, for a
JavaScript check, the script, read-only. When the script declares
[`allowedHosts`](/features/javascript-checks#allowed-hosts), the review shows them
resolved against the values you typed: "This script can only contact:
sso.acme.com". When the script expects secrets and declares no allowed hosts,
saving needs a checkbox: the script can send those credentials to any host it
reaches.

The check carries `solidping-template-source`: `<host>/<org>/<slug>` for a
template served by another instance, the URL when it fits in 200 characters
(its origin otherwise), or `document` for a pasted one; and
`solidping-template-hash`, the hash of what was copied, computed by the server.

**Check the template**, on such a check, reads the source again and says
whether the template is unchanged, changed (with a link to add it again as a
new check) or not reachable. Nothing is polled, nothing is resynced.

### Publish on solidping.io from a self-hosted instance

There is no push. Download the template as a file, then on solidping.io
create it with **From a URL** (or paste it), save it as a template, and share
it there.

### Turning sharing off

`SP_CHECK_TEMPLATE_SHARING=false` (config key `checks.template_sharing`, on by
default) turns sharing off for the whole instance: the public routes answer
404 and no template can be set to `link` or `listed`
(`403 TEMPLATE_SHARING_DISABLED`); going back to `private` still works.

### With the API

```bash
# Share a template by link (admin; "listed" needs a super admin)
curl -X PUT -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"visibility": "link"}' \
  https://solidping.example.com/api/v1/orgs/acme/checks/keycloak-login/template/visibility

# Read it, without signing in
curl https://solidping.example.com/api/v1/orgs/acme/check-templates/keycloak-login

# The listed templates of an instance (q, type, limit)
curl https://solidping.example.com/api/v1/check-templates

# Download a template as a file (any member, any visibility)
curl -H "Authorization: Bearer $TOKEN" -OJ \
  https://solidping.example.com/api/v1/orgs/acme/checks/keycloak-login/template/document

# Read a template for review: <org>/<slug>, a URL, or {"document": {...}}
curl -X POST -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"source": "https://solidping.io/api/v1/orgs/acme/check-templates/keycloak-login"}' \
  https://solidping.example.com/api/v1/orgs/mine/check-templates/resolve

# Create the check from what was reviewed: the server recomputes the hash
curl -X POST -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"template": "https://solidping.io/api/v1/orgs/acme/check-templates/keycloak-login",
       "document": { ... }, "hash": "...", "slug": "sso-login",
       "config": {"env": {"BASE_URL": "https://sso.mine.example"}, "secrets": {"PASSWORD": "..."}}}' \
  https://solidping.example.com/api/v1/orgs/mine/checks/from-template
```

## Reserved labels

`solidping-template`, `solidping-template-linked`, `solidping-template-source`
and `solidping-template-hash` are written by the template endpoints only. A
create, an update, an upsert or the MCP tools that add, change or remove one
answer `400 VALIDATION_ERROR` naming the label; sending back the stored value,
as a `GET` then `PATCH` round trip does, is accepted. They are not offered as
label suggestions.

[Config as code](/features/config-as-code) never fails a document for them: `apply`
and `import` keep the stored reserved labels of an existing check, drop them
from a check they create, and say so in their warnings.
