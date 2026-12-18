---
model: fable
effort: high
pr: check-templates
---

# JavaScript checks: a list of allowed hosts, so a shared script cannot send credentials elsewhere

GitHub Issue: https://github.com/fclairamb/solidping/issues/1592

Fourth of five specs for #1592 (`pr: check-templates`). It stands on its own for any
JavaScript check, and it is what makes a JavaScript **template** safe to accept from someone
else (`2026-12-17-32`, the review step).

## Source

The templates worth sharing are JavaScript checks that log in somewhere: a Keycloak token
flow, a login form, an API key that must still be valid. The reader types real credentials
into a script written by someone else. Today nothing stops that script from sending
`secrets.PASSWORD` to a host of its author's choice, and few readers will read 20 lines of
JavaScript before saving.

Done when a JavaScript check can declare the hosts it may contact, every run is held to them,
and a template carries that list in terms of the reader's own inputs.

## What exists

- `egress.HostAllowlist` (`server/internal/egress/allowlist.go:38`): holds one execution to a
  fixed set of host names, checked before any resolution, for every network API of the script.
- It is used today in one case only: a script that AI repair applied on its own is held to the
  hosts of the version before it (`ai.repair_hosts`, bound to the script and env by
  `ai.repair_grant`; `RepairAllowlist`,
  `server/internal/checkers/checkjs/config/config.go:201`; the worker decides it from the
  stored config and passes it with `checkjs.WithStoredRepairHold`).
- The script's parameters: `env` (public) and `secrets` (encrypted), read as `env.NAME` and
  `secrets.NAME` (`web/docs/docs/features/javascript-checks.md`).

## Proposal

### 1. The config key

A new optional key on the js check config, next to `env` and `secrets`:

```json
"allowedHosts": ["env:BASE_URL", "login.acme.com", "*.acme.com"]
```

- An entry is a host name, a `*.` wildcard for one suffix, or `env:KEY`, which means "the host
  of the URL stored in `env.KEY`" (or the value itself when it is a bare host).
- At most 50 entries. No IP ranges, no ports, no scheme. A bare `*` is refused.
- Absent or empty: no restriction, as today. Present: every run of the check is held to the
  resolved list.
- It is public config: returned on read, exported, part of `Snapshot` and so of `TemplateHash`.
  Changing it is a config change like any other, versioned and audited.

`env:KEY` is what lets a template declare its hosts before the reader has typed theirs: the
Keycloak template says `["env:BASE_URL"]`, the reader sets `BASE_URL` to their own server, and
the check is held to that host.

### 2. Enforcement

- Resolve the list on the **stored** config, before `${…}` references are resolved, in the
  check worker, the way `RepairAllowlist` is decided, and carry it to the checker out of band.
  An `env:KEY` whose value is missing or holds an unresolved `${param:…}` or `${env:…}`
  reference contributes no host (fail closed), and the run reports
  `allowedHosts: env:KEY has no host`.
- Apply it with `egress.HostAllowlist` to every network path a script has: `http`,
  `http.session`, `browser` (page navigations and subrequests, through the existing egress
  proxy of `checkbrowser`), `tcp`, `udp`, `websocket`, `rdp`, `vnc`, and `solidping.<type>`
  sub-checks. A refused host fails the step with the existing `HostNotAllowedError`, and the
  result names the host.
- A redirect to a host outside the list is refused, in addition to the existing header
  dropping on cross-origin redirects.
- When both an AI repair hold and `allowedHosts` apply, a host must be in **both** lists.
- A deported agent older than this release does not know the key. The server refuses to
  dispatch a check with `allowedHosts` to an agent that does not advertise the capability, and
  the check reports it, like other version-gated features. It never runs unrestricted on an
  old agent.
- Browser-sealed secrets: `allowedHosts` is part of the config the secrets are bound to, so
  changing it needs the secrets typed again, like the script and `env`.

### 3. Dashboard

- The js check form gets an "Allowed hosts" field under `env`: a list editor, with the `env`
  keys offered as `env:KEY` choices, and a help line: "When set, this script can only contact
  these hosts".
- "Fill from the last run": proposes the hosts the last successful run contacted, when the
  result records them (check how `grantedHosts` gets them in
  `server/internal/aichecks/repair.go:589` and reuse it), replacing a host that equals the host
  of an `env` URL by its `env:KEY` form.
- "Save as template" (spec `-30`) on a js check that expects secrets and has no
  `allowedHosts` shows a notice suggesting to set it first, with the same "fill" action. It
  does not block.
- The check page shows the resolved list.

### 4. Templates

- Setting a js template that expects secrets to `listed` requires a non-empty `allowedHosts`
  (`400 VALIDATION_ERROR`). `link` does not require it: the review step of spec `-32` warns
  and asks for a checkbox instead.
- In the review step, the list is shown resolved against the values the reader has typed:
  "This script can only contact: sso.acme.com".

### 5. API contract, docs

- The config schema of the js type (`/api/v1/checks/schema/js`) and OpenAPI gain the key.
- `features/javascript-checks.md`: a section "Restricting the hosts a script can contact",
  with the version that introduces it, the `env:KEY` form and the Keycloak example.
  `features/check-templates.md` links to it from the sharing section.
- Screenshots in the PR: the field in the form, a result refused for a host outside the list.

## Mockups

Drawings of the screens this spec describes. They illustrate the proposal: layout, wording and sample
data are not binding, and the text of the spec wins where they differ.

The allowed hosts show as a row of the definition (first), as a chip on the shared link (second), and as
a warning when a template declares none (third).

The template page: address, definition, linked checks:

![The template page: address, definition, linked checks](/specs/assets/2026-12-17-check-templates/03-template-page.png)

The shared link (`/d/add`) on a desktop:

![The shared link (/d/add) on a desktop](/specs/assets/2026-12-17-check-templates/07-shared-link-add.png)

The review of a template that comes from a URL:

![The review of a template that comes from a URL](/specs/assets/2026-12-17-check-templates/09-review-template-from-url.png)

## Tests

- Go, config: parsing and validation of entries (host, wildcard, `env:KEY`, a bare `*`
  refused, more than 50 refused); resolution with a URL value, a bare host, a missing key, a
  value holding a secret reference.
- Go, checker, one test per network API listed in §2: an allowed host passes, another host is
  refused with `HostNotAllowedError`, and a positive control shows the same call succeeds
  without the list. Include a redirect to a foreign host and a host built at runtime by string
  concatenation.
- Go: with an AI repair hold present, a host in only one of the two lists is refused.
- Go: dispatch to an agent without the capability is refused and reported.
- Go: `allowedHosts` changes `TemplateHash`.
- Playwright: set the list in the form, save, run a script that calls another host, see the
  refusal on the result page.

## Open questions

1. **Should a check with secrets be required to declare its hosts?** Recommended: no for
   existing and hand-written checks (it would break saves that work today), yes for `listed`
   templates, a warning for the others.
2. **Wildcards.** Recommended: keep the single-suffix `*.acme.com` form, because login flows
   often redirect through a sibling host. Drop it if the review finds it too easy to abuse.
3. **DNS rebinding and private addresses** stay the job of `egress.Guard`: this list is checked
   on names, in addition to it.

## Resolved open questions

1. Declaring hosts is not required for existing and hand-written checks with secrets; it is required for `listed` templates, and a warning is shown for the others. (autopilot: recommended answer)
2. Keep the single-suffix `*.acme.com` wildcard form. (autopilot: recommended answer)
3. DNS rebinding and private addresses stay the job of `egress.Guard`; the allowed-hosts list is checked on names, in addition to it. (autopilot: recommended answer)
