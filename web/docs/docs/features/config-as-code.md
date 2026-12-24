---
sidebar_position: 23
title: Config as Code
---

# Config as code

Keep an organization's checks in a file, in git, and let SolidPing reconcile
against it: export the current state, edit it, validate it in CI, and apply it
back. The file is the export document — there is no second schema to learn, and
no translation layer to drift.

Already on Terraform or OpenTofu? The [`solidping/solidping` provider](/terraform)
manages the same objects from there, and [Ansible](/ansible) can template this file and run `sp apply`.

```bash
sp checks export --file config.yaml   # bootstrap from live state
sp checks validate config.yaml        # offline: no token, no network
sp checks diff config.yaml            # has anything drifted?
sp apply -f config.yaml               # reconcile (prints the plan first)
```

## The round-trip guarantee

**A fresh export, fed straight back in, is a no-op.** That sentence is the
whole contract, and it is what makes everything else safe to build on:

```
export → validate  = 0 issues
export → dry run   = 0 created, 0 updated, 0 deleted, N unchanged
```

`created=0 updated=0 deleted=0` is the machine-readable *"the file matches the
instance"*. It is what a CI job asserts after a merge, and what tells you a
pull request really does change only what its diff shows.

The comparison is made on the **normalized effective** configuration, not on the
text: region spellings are folded, `expectedStatus` and `expectedStatusCodes`
are reconciled, periods are compared as durations, and document-level defaults
are resolved on both sides. So a difference reported in a plan is a real
difference.

An `update` entry names the fields that move:

```json
{"slug": "api", "action": "update",
 "changes": [{"field": "config.url",
              "from": "\"https://acme.com/api\"",
              "to": "\"https://acme.com/api-v2\""}]}
```

Secret values, and any value containing a `${param:…}` / `${env:…}` reference,
are masked as `***` (a generated `${var:…}` value is not a secret and is shown
as is) — a plan gets pasted into tickets and CI logs, and must
never be the thing that publishes a credential.

### `${env:}` references need the operator allowlist

A `${env:NAME}` reference only resolves for a name listed in
`SP_CHECK_ENV_ALLOWLIST` (comma-separated, empty by default) on the process that
runs the check — the server, and each private-location agent for its own checks.
`sp checks import` and `sp apply`, `--dry-run` included, refuse a file whose
`${env:NAME}` the server does not list, or lists but does not set, with
`VALIDATION_ERROR`; the two cases fail identically, so a plan never reveals
whether a server variable exists. Prefer `${param:…}` for anything the
organization should manage itself. Details:
[`${env:}` only reads allowlisted variables](/cli#env-allowlist).

:::warning Upgrading to a version with the allowlist
Existing `${env:NAME}` references are kept, but stop resolving until the name is
listed: those checks go red with `unresolved secret reference: env:NAME` on
their next run, and re-applying a file that carries them is refused. Set
`SP_CHECK_ENV_ALLOWLIST` on the server and on every private-location agent
before or right after upgrading. No migration is needed. See the
[upgrade note](/cli#env-allowlist) for the secret-rotation advice.
:::

### Two things a plan will tell you about

**`unmanaged` is drift, not agreement.** It means the check exists but no
manifest owns it yet. For an organization that has never run `sp apply`, *every*
check is unmanaged — so an unmanaged entry carries its field diff like any
other, and `sp checks diff` exits non-zero for a file that does not match, no
matter who owns the checks.

**`escalationThreshold` is reported but cannot be applied.** The export carries
it, but no write request does, so editing it in the tracked file changes nothing
on the instance. The plan reports the difference and warns, naming the field and
the checks — rather than answering `unchanged` for a file that genuinely
differs. Everything else in the document applies normally.

## Canonical spellings

A file and a server can write the same thing two ways. Where that is possible,
SolidPing accepts both and emits one:

| | Written by export | Also accepted |
|---|---|---|
| Private location | `@paris` | `@acme/paris` |
| HTTP status expectation | `expectedStatusCodes: [200]` | `expectedStatus: 200` |

**The folded `@location` is canonical.** `@acme/paris` (the older
fully-qualified form) is normalized to `@paris` on the way in when `acme` is
your own organization, and refused when it names somebody else's. The two are
*the same region*: a file written the long way plans as `unchanged`, never as a
change.

**`expectedStatusCodes` supersedes `expectedStatus`.** Setting both is an
error rather than a silent preference, because the loser would be dead config
that still looks meaningful.

## Region placement

An automatically placed check exports as `placement: auto` with its
`regionCount` and `regionPool`, and no `regions` (they are the scheduler's
current choice, not part of the document). `placement: auto` with no `regions`
switches an existing pinned check to automatic placement; an explicit `regions`
list pins a check. See [Region placement](./region-placement.md).

`failQuorum` (`all`, `majority` or a number) is exported only when it is not
the default. A document that leaves it out puts the check back on the default,
and the plan shows that change.

`inverted` flips the meaning of the result — a succeeding check reports down
and a failing one up (see [Inverted result](./check-types.md#inverted-result)).
It exports as `inverted: true` only when set; leaving it out puts the check
back on the default (`false`), and the plan shows the change. It round-trips:
the export carries it and an import or apply restores it.

## What `secrets: stripped` means

Every export carries `secrets: stripped`, and it is a promise about two sets of
keys:

- **Declared secrets** — passwords, private keys, `secretHeaders`, `basicAuth`,
  a JS check's `secrets` map. These live encrypted and never appear in any API
  response either.
- **Export-redacted fields** — keys that are perfectly ordinary at rest but must
  not reach a committed file: an email check's ingest token, and an SMTP probe's
  `delivery_to` (which contains one).

Both are **restored on import**, which is why a stripped export re-imports
cleanly and why re-applying one never rotates a token or breaks a paired
check. An email check's token is also never *taken* from a document: an
existing check keeps its own, and a new one always gets a fresh token from the
server, so an inbound address cannot be carried over to another instance. A file marked `secrets: stripped` is not an incomplete file, and the
validator does not treat it as one.

A secret you *do* want in version control belongs in a reference:

```yaml
config:
  url: https://sso.acme.com/token
  method: POST
  body: "grant_type=password&username=probe&password=${param:sso-authtest-password}"
```

The reference is what is stored and what comes back out; the value is resolved
when the check runs. Manage those values under **Organization → Variables** or
with `sp params set`.

### Generated values

A `${var:NAME}` reference is replaced by a value SolidPing generates on every
run. Use it to get past a CDN or a caching proxy that would otherwise answer
with a cached 200 while the origin is down.

| Name | Value | Example |
|------|-------|---------|
| `${var:timestamp}` | UTC time, 17 digits `YYYYMMDDhhmmssSSS` | `20261012143005123` |
| `${var:iso8601}` | UTC time to the second | `2026-10-12T14:30:05Z` |
| `${var:uuid}` | Random UUID (v4) | `3f6c1a2e-8b4d-4f0a-9c1e-2d7b5a9e0f13` |
| `${var:random}` | 8 characters from `a-z0-9` | `k3x9q0az` |

```yaml
config:
  url: https://acme.com/health?cb=${var:timestamp}
  headers:
    X-Request-Id: ${var:uuid}
```

- Every occurrence of a name gets the same value within one run, and a new
  value on the next run. Each region gets its own.
- Names are lowercase. An unknown name (`${var:UUID}`, `${var:foo}`) is refused
  when the check is saved or validated.
- The result stores the URL with the generated values. A `${param:…}` in the
  same URL stays a reference there, never the secret.
- A deported agent older than this release does not know `${var:…}`: its runs
  report `unresolved secret reference: var:…` as an error result. Upgrade the
  agent first.

## Validating in CI

`POST /api/v1/orgs/:org/checks/validate` accepts a whole document — JSON or
YAML — and answers with **every** problem at once:

```json
{
  "valid": false,
  "issues": [
    {"slug": "api", "field": "regions", "code": "REGION_FORMAT",
     "message": "region \"Paris!\" must be a slug or \"@private-location\""}
  ]
}
```

`code` is stable and `message` is prose, so a pipeline branches on the code and
never on the wording. Any organization **member** may call it — validating
changes nothing, and a job that only asks "is this file valid?" should not need
a token that could delete checks. Add `?plan=true` (admin) to get the reconcile
plan back in the same call.

Offline, with no token at all:

```bash
sp checks validate config.yaml
```

This runs the server's own rules, shipped in the same binary — which is the
point. A validator that re-implements the rules falls behind the day a check
type is added, and then reports the server's own export as broken.

Two rules need your organization and so are answered only by the endpoint: does
a `${param:…}` reference resolve, and does the check already exist. The second
matters because a `secrets: stripped` document legitimately omits a declared
secret for a check that exists (the import restores it) and illegitimately for
one that does not. Offline, `sp checks validate` assumes the check exists; post
the file to the endpoint when you want the answer the write path will give.

Get `sp` into a pipeline from the release assets or the image — see
[the CLI page](../cli.md#installing).

## Reconciling, and deleting safely

`sp apply` adds what `import` deliberately does not: **delete-by-absence**,
inside a scope you opt into. Applying stamps every check it owns with a reserved
label, and only checks carrying that label are ever deleted. Anything you
created by hand shows up in the plan as `unmanaged` and is left alone.

Deleting further requires `--prune`, and is capped (10 by default) unless you
pass `--force` — a bad manifest cannot quietly wipe a fleet.

```bash
sp apply -f config.yaml --dry-run          # plan only
sp apply -f config.yaml                    # prompts, then applies
sp apply -f config.yaml --prune --yes      # non-interactive, deletes by absence
```

## Check templates

The reserved [check template](/features/check-templates) labels
(`solidping-template` and its `-linked`, `-source`, `-hash` siblings) are
written by SolidPing only. `apply` and `import` keep the stored ones of an
existing check whatever the document says, drop them from a check they create,
and report it in their warnings instead of failing the document. They never
show up as a change in a plan.

## Beyond checks: channels, maintenance windows and status pages

A manifest can also carry `channels`, `maintenanceWindows` and `statusPages`
next to `checks` (same `version`). At least one kind must be non-empty, so a
manifest of only status pages is valid. A kind whose array is absent or empty is
**not reconciled at all**: it is never pruned, so you can manage one kind per
file.

```yaml
version: 2
organization: prod            # the manifest name; owns every row it creates
checks:
  - { name: Web, slug: web, type: http, config: { url: https://acme.example } }
channels:
  - slug: ops-alerts
    name: Ops alerts
    type: ntfy
    settings:
      topic: acme-ops
      auth_token: ${env:ACME_NTFY_TOKEN}
maintenanceWindows:
  - slug: nightly-patching
    title: Nightly patching
    startAt: 2030-01-01T02:00:00Z
    endAt: 2030-01-01T03:00:00Z
    recurrence: daily
    checks: [web]              # check slugs
statusPages:
  - slug: public
    name: Public status
    visibility: public
    sections:
      - { slug: core, name: Core, checks: [web] }
```

- **Identity.** Status pages match on `slug`. Channels and maintenance windows
  have an optional, per-organization-unique `slug` (settable through the API as
  well); `sp apply` matches on it. A row that has no slug is never touched,
  except that a manifest entry whose slug is unused adopts a slug-less row with
  exactly the same name (title for a window) when that is unambiguous, so a
  bootstrapped manifest does not create duplicates.
- **Ownership.** Every row apply writes is stamped with the manifest name
  (`managed_by`). `--prune` only deletes rows owned by the manifest, under the
  same deletion cap (counted across all kinds). An existing row with the slug
  but another owner shows as `unmanaged` in the plan and is adopted by the
  apply, like a check.
- **Order.** Checks, channels, maintenance windows, status pages; prune runs
  pages, windows, channels. References (`checks:` of a window or a section) are
  check slugs, resolved after the checks of the same manifest, so a window can
  reference a check created by the same apply. An unknown reference refuses the
  whole manifest before anything is written.
- **Status page sections.** `sections` is authoritative when present (sections
  absent from it are removed; resources follow the manifest order); omit it to
  leave a page's sections alone.
- **Channel secrets.** Write `${env:NAME}` or `${param:key}` references, never
  values. Notification senders do not resolve references at send time, so a
  channel's references are resolved **when the manifest is applied** and the
  value is stored encrypted like any channel secret; rotating the secret means
  applying again. The plan masks secret settings. A reference is only
  accepted under a setting the channel type keeps encrypted (for example
  `auth_token` for ntfy, `access_token` for Slack) or under its webhook URL:
  under any other setting, such as the plain `headers` of a webhook, the apply
  is refused, because that setting is stored in clear.
- **Webhook URLs and headers.** An export keeps the scheme and host of a webhook
  URL and the names of a webhook's plain `headers`, and replaces the rest with
  `…` (header values are masked since the release after v0.77.0). On apply, `…`
  means "keep the stored value", per header, so you can change one header and
  leave the others masked. A masked header with no stored value is refused:
  give it a real value. A header that carries a credential, such as
  `Authorization`, belongs in `secretHeaders`, which is stored encrypted, is
  never exported and takes a `${env:NAME}` or `${param:key}` reference.

`sp checks export --all-kinds` (API: `GET /orgs/:org/export`) writes all four
kinds from a live organization. Secrets are left out (`secrets: stripped`); a
channel or window without a slug gets one derived from its name. The plan
printed by `sp apply` is grouped by kind. The kind-neutral endpoint is
`POST /orgs/:org/apply`; `POST /orgs/:org/checks/apply` keeps working.
