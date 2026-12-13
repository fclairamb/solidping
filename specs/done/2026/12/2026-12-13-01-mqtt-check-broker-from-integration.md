---
model: opus
effort: high
pr: own
automerge: false
---

# An `mqtt` check repeats the broker settings that the MQTT integration already holds

## Problem

Issue #1410, part 1. Florent, 2026-12-12: "can you tell me how you will design [#1410]?", then
"create a PR with a spec" on the proposal.

- The MQTT notification channel (#1403, PR #1407) holds a broker URL, a username, a password and a
  TLS option (`notifications/mqtt.go:87-97`). The password is stored encrypted
  (`crypto/credentials/conn_secrets.go:42`).
- That broker usually also carries the messages of the user's devices, which `mqtt` checks read
  (subscribe mode, spec 2026-12-10-01).
- An `mqtt` check has its own `host`, `port`, `username`, `password`, `tls` and `verifySsl`
  (`checkers/checkmqtt/config/config.go:54`), and `host` is required (`:289`). Ten checks on one
  broker repeat the same settings ten times, and a password change means editing each check.
- A check can already point at an integration: `freebox_line` does it with `connectionUid`
  (`checkers/checkfreeboxline/config/config.go:30`). Its resolver runs inside the checker and
  reads the server's database (`app/server.go:5153`), so it cannot run on an agent. An `mqtt`
  check often runs on an agent (a broker on a LAN), so it needs another way.

## Proposal

Paths without a prefix are under `server/internal/`. Line numbers are those of `main` on
2026-12-13.

The reference is stored, never its value. It is resolved by the server at the claim and dispatch
boundary, into an overlay laid over the stored config, as `${param:}` references are
(`checkworker/checkjobsvc/paramrefs.go:33`, spec 2026-09-11-03). The checker and the agent do not
change.

1. **Config key.** Add `connectionUid` (string, optional) to `MQTTConfig`
   (`checkers/checkmqtt/config/config.go:54`, `FromMap` `:95`, `GetConfig` `:220`): the UID of an
   integration of type `mqtt` (`db/models/integration.go:32`) in the check's organization. Same
   name as `freebox_line`.
   - `Validate` (`:289`): `connectionUid` is exclusive with `host`, `port`, `username`, `password`,
     `tls` and `verifySsl`. Setting it with any of them is a `VALIDATION_ERROR` naming that field.
     `host` is required only when `connectionUid` is empty.
   - `topic`, `mode`, `timeout`, `requestTopic`, `requestPayload`, `waitForPath`,
     `jsonPathAssertions`, `outputPaths` and `tunnelCheckUid` stay on the check.
   - A check without `connectionUid` behaves exactly as today.
   - `checkers/schemas/mqtt.json`: add the key and take `host` out of `required` (`:87`), through
     the generator (`server/gen/checkerschema/`), not by hand.
   - `ValidateSpec` (`checkers/checkmqtt/config/validate.go:14`) builds the default name and slug
     from `host` (`:34`, `:38`). With `connectionUid` and no host, the name defaults to the topic
     (`requestTopic` in roundtrip mode with no `topic`) and the slug to `mqtt-` followed by the
     topic slugified. Neither may contain the integration's UID or its broker host.

2. **Overlay.** New `checkworker/checkjobsvc/connrefs.go`, next to `paramrefs.go`:
   `ConnectionOverlay(ctx, store, orgUID, checkType, config) (map[string]any, error)`. It returns
   an empty overlay for any type other than `mqtt` and for a config without `connectionUid`.
   Otherwise it loads the integration, reads its settings with the secrets decrypted (what
   `EffectiveSettings` does, `handlers/integrations/service.go:2501`), and maps them:

   | Integration setting (`notifications/mqtt.go:87-97`) | Check config |
   |---|---|
   | `broker_url` host | `host` |
   | `broker_url` port (default 1883, 8883 for `mqtts`) | `port` |
   | `broker_url` scheme `mqtts` | `tls: true` |
   | `username`, `password` | `username`, `password` |
   | `tls_skip_verify: true` | `verifySsl: false` |

   - The integration's `client_id`, topics, `qos` and `retain` are not used. The check keeps its
     own random client ID: a second session with the channel's `client_id` would make the broker
     disconnect the first one.
   - The integration must exist, be of type `mqtt`, be enabled (`db/models/integration.go:168`),
     not be deleted, and belong to `orgUID`. The organization is compared at each resolution, not
     only at save. Any failure is an error the caller turns into an explicit `error` result
     ("MQTT integration not found"), as it does for an unresolvable `${param:}`: never a run
     against an empty host.
   - The runtime allow/deny policy of integrations (spec 2026-12-12-06,
     `notifications.CheckTypeAllowed`, used at `app/server.go:5164`) applies: a forbidden type is
     an error result.
   - The overlay is never written to a row. A change on the integration applies at the next run.

3. **In-process path.** `DirectBackend.resolveParamRefs` (`checkworker/backend/direct.go:180`)
   also calls `ConnectionOverlay` and merges its keys into `job.ParamOverlay`
   (`db/models/check_job.go:122`). `materializeConfig` (`checkworker/worker.go:1304`) already
   folds that overlay in at the last moment, so the password stays out of the per-job log line.

4. **Agent path.** `sealJobForSystemAgent` (`handlers/agentws/handler.go:1670`) adds the
   connection overlay to the overlay it passes to `sealSecretsFor` (`:1684`). The resolved values
   travel inside the sealed envelope and `connectionUid` stays in the wire config. The agent
   merges the envelope over its config as it does today.

5. **Masking.** The resolved password must be masked in results like any resolved secret.
   - In-process: add the overlay's `password` to the values `materializeConfig` collects in
     `ResolvedRefValues` (`checkworker/worker.go:1262`).
   - Agents: `maskAgentResult` (`handlers/agentws/result_masking.go:27`) returns early when the
     config holds no `${...}` reference (`:31`). A config with `connectionUid` must go through
     the masking too, with `ConnectionOverlay` recomputed there.

6. **Save-time validation.** New `validateMQTTConnectionConfig` in `handlers/checks/`, called
   where `validateTunnelConfig` is (`handlers/checks/validate.go:464` and `service.go:2448`):
   `connectionUid` must name an enabled `mqtt` integration of the check's organization. Another
   organization's UID answers the same error as an unknown one.

7. **Deleting a referenced integration.** `DeleteIntegration`
   (`handlers/integrations/service.go:1971`) refuses with a new `ErrIntegrationInUse` when `mqtt`
   checks reference the integration: `409 CONFLICT`, with the checks' names in `detail`, as
   `assertNotUsedAsTunnel` does for tunnels (`handlers/checks/tunnel.go:237`, `ErrTunnelInUse`
   `:20`, mapped at `handlers/checks/handler.go:1263`). Disabling the integration is not refused:
   the checks then report the error of step 2.

8. **Egress.** No change. The check's dial goes through the executing worker's egress guard as
   today. The integration's URL was validated against the server's egress policy when it was saved
   (`ValidateMQTTSettings`, `notifications/mqtt.go:494`). Where that policy refuses private
   addresses (the hosted service), a LAN broker cannot be an integration: such a check keeps
   explicit host settings and runs on an agent.

9. **Dashboard.** `mqttModule` (`web/dash0/src/components/checks/form/types/messaging.tsx:574`,
   state `:549`) gets a "Broker" choice: "Enter settings" (today's fields) or "Use an MQTT
   integration" (a picker of the organization's `mqtt` integrations, with a link to create one).
   Choosing the integration hides the host, port, credentials and TLS fields and clears them from
   the saved config. The integration's delete button shows the 409 with the checks' names. Read
   the design reference first (`web/dash0/src/routes/orgs/$org/design-reference.tsx`).

10. **Config-as-code.** `sp checks validate` runs the checker's `Validate`, so the exclusivity
    rule of step 1 applies offline. The existence of the integration is checked by
    `POST /api/v1/orgs/:org/checks/validate` only, as for `${param:}` (`web/docs/docs/cli.md:159`).
    The check export keeps `connectionUid` as is.

11. **Docs.** `web/docs/docs/features/check-types.md:1378` (MQTT check: the key, the exclusivity,
    the limit of step 8), `web/docs/docs/configuration/notifications.md:889` (MQTT channel: "also
    usable by checks", with a link), `server/internal/app/openapi/openapi.yaml`,
    `wiki/api-specification/`, and a `CHANGELOG.md` entry (`wiki/conventions/changelog.md`).

## Tests

- `server/internal/checkers/checkmqtt/config/config_test.go`:
  - `connectionUid` alone is valid, with no `host`.
  - `connectionUid` with each of `host`, `port`, `username`, `password`, `tls`, `verifySsl` is
    refused, and the error names that field.
  - Neither `connectionUid` nor `host` is refused (`host` required).
  - `GetConfig` round-trips `connectionUid`.
  - `ValidateSpec` with `connectionUid` and no name gives a non-empty name and a valid slug.
- `server/internal/checkworker/checkjobsvc/connrefs_test.go`:
  - `mqtt://broker.acme.com` gives port 1883 and no `tls`. `mqtts://broker.acme.com` gives port
    8883 and `tls: true`. `mqtts://broker.acme.com:8884` keeps 8884.
  - `tls_skip_verify: true` gives `verifySsl: false`.
  - The password comes from the encrypted settings.
  - An integration of another organization, of another type, disabled, deleted, or unknown: an
    error, and no overlay.
  - A check of another type, or an `mqtt` check without `connectionUid`: an empty overlay and no
    database read.
- `server/internal/checkworker/` (in-process run against the test broker):
  - A check with `connectionUid` and no host runs against the integration's broker, in roundtrip
    and subscribe modes.
  - Changing the integration's password changes the next run without touching the check.
  - A reference that no longer resolves gives an `error` result with the message, and the job is
    rescheduled.
  - The password appears neither in `checks.config`, nor in the job log line, nor in the stored
    result (a result that echoes the password is masked).
- `server/internal/handlers/agentws/`:
  - The wire job of an agent holds `connectionUid` and no `password` in its clear config. The
    password is in the sealed envelope only.
  - An agent result that echoes the password is stored masked.
- `server/internal/handlers/checks/`:
  - Saving with the UID of another organization's integration is refused, with the same error as
    an unknown UID.
  - Saving with the UID of a non-`mqtt` integration is refused.
  - `POST /checks/validate` reports a `connectionUid` that does not exist.
- `server/internal/handlers/integrations/`:
  - Deleting a referenced integration answers 409 and names the checks.
  - Deleting an integration no check references still answers 204 (positive control).
- `web/dash0/src/components/checks/form/types/mqtt.test.ts`: choosing the integration removes
  `host`, `port`, `username`, `password`, `tls` and `verifySsl` from the saved config. Going back
  to "Enter settings" removes `connectionUid`.
- `web/dash0/e2e/` (new Playwright spec): create an `mqtt` check with the integration picker, then
  see the 409 message when deleting the integration.

## To verify

- Where the test run of the check form (`handlers/checktestrun/handler.go:137`) and "Run now"
  (`handlers/checkrunnow/service.go:273`) resolve `${param:}` today. No call to `ParamOverlay` was
  found in `handlers/checktestrun/`. The connection overlay goes at the same place, and a test
  covers each.
- Whether `checkjobsvc` can read decrypted integration settings without importing
  `handlers/integrations` (an import cycle is likely). If not, the decryption goes behind a small
  interface that the server wires, as `secretref.ParamStore` is for parameters.
- The tunnel hop sealing (`handlers/agentws/handler.go:1614`) passes no overlay. An `mqtt` check
  is never a hop, so nothing is expected there: confirm.
- Whether the system-agent path (`sealJobForSystemAgent`) is the only place a job is sealed for an
  agent, or an organization's own agents go through another function.
- How `materializeConfig` builds `ResolvedRefValues` when the overlay holds a value that replaces
  no reference (`checkworker/worker.go:1262-1275`): the early return at `:1272` must not skip the
  connection overlay.

## Out of scope

- Passive listening ("no message for X"):
  `specs/done/2026/12/2026-12-13-07-mqtt-listening-through-a-broker-check.md`.
- Moving `freebox_line` to the same overlay.
- Other integration types as a source of check settings.
