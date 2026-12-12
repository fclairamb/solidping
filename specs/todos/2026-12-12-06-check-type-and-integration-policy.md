---
model: sonnet
effort: high
---

# Let an operator restrict check types and integrations at runtime, enforced by the API

GitHub Issue: https://github.com/fclairamb/solidping/issues/1402

## Source

A user asked for two `SP_*` variables to forbid some check types (e.g. a game-server check) and
some integrations (e.g. Telegram) on an instance: `SP_DISABLE_CHECK_TYPE` and
`SP_DISABLE_INTEGRATION`, comma-separated.

The maintainer answered with the design this spec follows:

- Check types: no new variable. Keep `checkers.enabled` / `checkers.disabled`
  (`SP_CHECKERS_ENABLED` / `SP_CHECKERS_DISABLED`), make them **system parameters** (changeable
  at runtime, env still wins), and make the API **reject** a disabled type with
  `VALIDATION_ERROR`, except when every region is a private location, as plugins do today.
- Integrations: the same shape, `integrations.enabled` / `integrations.disabled`
  (`SP_INTEGRATIONS_ENABLED` / `SP_INTEGRATIONS_DISABLED`), values = connection type ids
  (`telegram-bot`, `slack-webhook`, `webhook`...), enforced on connection create/update **and**
  at send time for connections that already exist. The dashboard hides disabled integrations as
  it hides disabled check types.
- Naming: domain first, plural, allow/deny pair (the issue's `SP_DISABLE_*` names are not used).
- Org-level restriction (the resolver's `orgDisabled` argument): later, if needed. **Out of
  scope here.**

The report is right that nothing restricts integrations today, and half right on check types:
a server-level blocklist exists, but it is a per-process capability, not a policy the API
enforces.

## Problem

**Check types.**

- `server/internal/config/config.go:561` `CheckersConfig.Enabled` / `.Disabled` are read once
  by koanf at startup (`config.go:3057` notes they are koanf-reachable as
  `SP_CHECKERS_ENABLED` / `SP_CHECKERS_DISABLED`). They are not in the system parameter table
  (`server/internal/systemconfig/systemconfig.go:367` `getKnownParameters`), so they cannot be
  set from the admin settings nor changed without a restart.
- `server/internal/checkers/checkerdef/activation.go:24` `NewActivationResolver` freezes the
  enabled set at construction. It is built three times at startup from `cfg.Checkers`:
  `server/internal/app/server.go:554` (checks service), `server/internal/app/server.go:1122`
  (check-types endpoint and MCP), `server/internal/checkworker/worker.go:552` (worker
  advertising and `checkjs` gate).
- `server/internal/handlers/checks/validate.go:623` `validatePluginActivation` rejects a
  disabled type **only for plugin types** (`ct.IsPlugin()`). A built-in type in
  `SP_CHECKERS_DISABLED` (say `dns`) created through the API or MCP is accepted, stored, and
  then never runs because no worker advertises it: a silent dead check. The dashboard hides it
  (`web/dash0/src/components/shared/check-form.tsx:568` filters on `enabled`), so only API, MCP,
  CLI and manifest-apply callers hit this.
- A blocklist alone lets every check type added in a later release through; `checkers.enabled`
  (allowlist) exists but has the same enforcement gap.

**Integrations.**

- There is no generic gate. Only per-channel switches exist (`msteams.enabled` at
  `systemconfig.go:783`, `telegram.*` in public config). The connection type set is
  `server/internal/db/models/integration.go:13-72`; accepted types are
  `server/internal/handlers/integrations/service.go:590` `validConnectionTypes`.
- Create `service.go:506`, update `service.go:1307` and test `service.go:2108` never consult a
  policy. Delivery resolves a sender with `notifications.GetSender`
  (`server/internal/notifications/registry.go:11`), called from
  `server/internal/jobs/jobtypes/job_notification.go:177` and `service.go:2153`: nothing stops
  an existing connection of a forbidden type from sending.
- The dashboard's type picker is a hard-coded list
  (`web/dash0/src/routes/orgs/$org/integrations.new.tsx:52` `ALL_TYPES`, filtered by
  `canNotify`/`canSource` at `:154`), with no server input.

**Docs.** `SP_CHECKERS_ENABLED` is only mentioned in passing in
`web/docs/docs/features/plugins.md:316`; `web/docs/docs/configuration/index.md` § Check Types
(line 240) does not list `SP_CHECKERS_ENABLED` / `SP_CHECKERS_DISABLED`, and there is no
integrations section for a policy.

## Why a spec

- A new system parameter set, runtime reload across instances, an API behaviour change
  (new `VALIDATION_ERROR` cases on check and connection writes) and a public-config/API field
  the dashboard reads: several subsystems (config, systemconfig, checks, integrations,
  notification job, worker, dashboard, docs).
- Well over ~4 source files / ~150 lines with tests.
- Authorization-like scope: what an org may create on an instance.

## Proposal

### 1. System parameters

Add to `systemconfig.go` (keys, definitions in `getKnownParameters`, `ApplyFunc` parsing a
comma-separated string or a JSON array into `[]string`, trimmed, empty items dropped):

| Key | Env var | Applies to |
|---|---|---|
| `checkers.enabled` | `SP_CHECKERS_ENABLED` | `cfg.Checkers.Enabled` |
| `checkers.disabled` | `SP_CHECKERS_DISABLED` | `cfg.Checkers.Disabled` |
| `integrations.enabled` | `SP_INTEGRATIONS_ENABLED` | new `cfg.Integrations.Enabled` |
| `integrations.disabled` | `SP_INTEGRATIONS_DISABLED` | new `cfg.Integrations.Disabled` |

- Keep the env variable names unchanged (backward compatible); the koanf binding stays, the
  system parameter overlay is authoritative (env > DB > YAML/default, as `Initialize` at
  `systemconfig.go:1638` does).
- New `config.IntegrationsConfig{Enabled, Disabled []string}` (`koanf:"integrations"`) on
  `config.Config`, YAML-configurable like `checkers`.
- Semantics, identical for both: a non-empty `enabled` is an allowlist (unknown ids ignored);
  `disabled` is removed afterwards. `checkers.enabled_labels` stays YAML-only, unchanged.
- At startup, log a WARN for every id in these lists that matches no known check type /
  connection type (typo guard), never fail.

### 2. Live policy

Runtime-changeable means a value saved in the admin settings takes effect without a restart, on
every instance:

- Add a small live holder (e.g. `systemconfig.Policy` or fields on `config.Config` behind an
  atomic snapshot, following `sso_live.go:98` `InstallSSOReloader`): re-resolved with the same
  precedence on save (`server/internal/handlers/system/service.go:405`, next to
  `IsSSOParameterKey` → add `IsPolicyParameterKey` for `checkers.enabled|disabled` and
  `integrations.enabled|disabled`) and on a TTL (reuse `config.SSOConfigRefreshTTL` or a
  sibling constant) so other instances catch up.
- `ActivationResolver` reads the enabled/disabled lists from that live source instead of
  freezing them (keep the SaaS unsafe-plugin rule and `localSocketOnServer`, which stay
  startup-derived). The three construction sites keep sharing one constructor.
- Workers: an in-process worker (server binary) uses the live resolver, so it stops/starts
  advertising a type after a change. A standalone **agent** keeps reading its own host's
  `checkers.*` config only (today's documented semantics, `worker.go:546`): no change.

### 3. Check types: API enforcement

- Generalise `validatePluginActivation` (`validate.go:623`) into `validateTypeActivation`:
  drop the `ct.IsPlugin()` condition, so any known type the server resolver disables is rejected
  with `checkerdef.NewConfigError("type", ...)` → `VALIDATION_ERROR` on create, update, the
  region-only PATCH (`validateRegionGates`), `ValidateCheck` and manifest apply, unless every
  resolved region is a private location (unchanged rule).
- Message: keep `ErrPluginTypeDisabled` wording for plugins; for other types, e.g. "the `<type>`
  check type is disabled on this deployment: pin the check to one of your private locations to
  run it on your own agent".
- Existing checks of a type disabled later: not deleted, not rejected on read; they stop running
  (no worker claims them), as today. Validation runs on the type, so an update of such a check
  returns `VALIDATION_ERROR` unless it moves to private regions (Open question 1). Delete always
  works.

### 4. Integrations: enforcement

- New resolver (e.g. `models.IsConnectionTypeAllowed(t, policy)` or an
  `integrations.Policy` type) reading the live lists.
- `CreateIntegration` / `UpdateIntegration` (`service.go:506`, `:1307`): a forbidden type →
  `VALIDATION_ERROR` on field `type` ("the `<type>` integration is disabled on this
  deployment"). Delete and list keep working on existing rows.
- `TestIntegration` (`service.go:2108`) and the notification job
  (`job_notification.go:177`): a forbidden type does not send. The job returns a
  `jobdef.NewPermanentError` (no retries), logged at INFO/WARN with the connection uid and type,
  never a crash or a retry storm. Prefer one shared check right before `GetSender` so the two
  delivery paths cannot diverge. Data-source types (e.g. `freebox`, `kubernetes`) are covered at
  create/update too; check where they are consumed and skip them when forbidden.
- Listing: each connection in `ListIntegrations` gets `allowed: false` (or
  `disabledReason: "server"`) when its type is forbidden, so the dashboard can label it.

### 5. Exposure to the dashboard

- Add the effective integration policy to an endpoint the dashboard already reads, e.g. the
  public config (`server/internal/handlers/publicconfig/handler.go`): `integrations:
  {disabledTypes: [...]}` (the resolved forbidden set, so the UI need not reimplement the
  allowlist logic). If exposing it unauthenticated is judged undesirable, use an org-scoped
  endpoint instead (see Open questions).
- Check types already come with `enabled` / `disabledReason` from the check-types endpoint: no
  change beyond the live resolver.

### 6. Dashboard (`web/dash0`)

- `integrations.new.tsx`: filter `ALL_TYPES` by the server policy (hide forbidden types, as
  `check-form.tsx:568` hides disabled check types). A direct `?type=<forbidden>` URL falls back
  to the picker.
- Integration list and detail: an existing connection of a forbidden type shows a
  "Disabled on this server" badge (`data-testid="integration-disabled-badge"`), and its
  test button is disabled.
- Admin system settings: the four keys appear where system parameters are edited (they come
  from the parameter table; check the settings page needs no hard-coded list).
- i18n for every new string, in every locale the dashboard ships.

### 7. Tests

- `systemconfig`: parsing (CSV, JSON array, whitespace), env beats DB, DB beats YAML.
- `checkerdef`: resolver reflects a changed live list without being rebuilt.
- `handlers/checks`: a built-in type in `checkers.disabled` → create/update/region PATCH/validate
  return `VALIDATION_ERROR`; same with private-only regions → accepted; allowlist case.
- `handlers/integrations`: create/update of a forbidden type → `VALIDATION_ERROR`; test →
  refused; list marks it.
- `jobtypes`: notification job on a forbidden connection → permanent error, sender never called.
- Saving the parameter through the system API takes effect without restart (handler-level test).
- Dashboard: Vitest for the type-picker filter; a Playwright test if the integrations pages
  already have one to extend.

### 8. Docs

- `web/docs/docs/configuration/index.md` § Check Types: add `SP_CHECKERS_ENABLED` and
  `SP_CHECKERS_DISABLED` rows (allowlist / blocklist, check type ids, also system parameters
  `checkers.enabled` / `checkers.disabled`, runtime-changeable, env wins, API rejects them
  except on private locations).
- Same file: a new "Integrations" subsection with `SP_INTEGRATIONS_ENABLED` /
  `SP_INTEGRATIONS_DISABLED`, listing the connection type ids, and saying existing connections
  of a forbidden type stop sending.
- `web/docs/docs/features/plugins.md:316`: link to the new rows.
- The YAML example (`config.yml` section) gets an `integrations:` block.
- Changelog entry if the repo keeps one by hand.

## Open questions

1. **Updating an existing check of a type disabled later.** Recommended: reject the update
   (`VALIDATION_ERROR`) unless it moves to private regions; delete stays allowed. Trade-off: a
   user cannot even rename such a check, but allowing edits would let a check of a forbidden
   type look healthy and maintained while it never runs.
2. **Where the dashboard reads the integration policy.** Recommended: the public config
   (`GET /api/v1/config`), which the dashboard already caches and which carries other
   instance-level feature flags (`telegram.enabled`). Trade-off: it reveals to an anonymous
   caller which integrations are forbidden, which is low-sensitivity instance metadata.
3. **Existing connections of a forbidden type at send time.** Recommended: skip with a permanent
   job error and a log line, no event or email to the org. Trade-off: an org relying on that
   channel gets no alert through it and no signal beyond the dashboard badge; an incident event
   could be added later.

## Closing the issue

This spec closes #1402. The implementing PR body **must** carry one `Closes #1402` line so the
squash-merge closes it. When the spec is archived to `specs/done/`, verify the issue is closed
and, if the merge did not close it, close it by hand:

    gh issue close 1402 --comment "Implemented by <PR or commit>; spec: <archived spec path>"
