# MQTT check: take the broker from an MQTT integration

## Source

Issue #1410, part 1. Florent, 2026-12-12: "can you tell me how you will design [#1410]?", then
"create a PR with a spec" on the proposal.

## Why

The MQTT notification channel (#1403, PR #1407) holds a broker URL, credentials and TLS settings.
That broker usually also carries the messages of the user's devices, which `mqtt` checks read
(subscribe mode, spec 2026-12-10-01). Today every `mqtt` check repeats host, port, username,
password and TLS settings, and a password change means editing each check.

## Design

### Config

One new optional key on the `mqtt` check: `connectionUid`, the UID of an integration connection of
type `mqtt` in the same organization. Same name as the `freebox_line` check uses.

- `connectionUid` is exclusive with `host`, `port`, `username`, `password`, `tls` and `verifySsl`:
  setting it with any of them is a `VALIDATION_ERROR` naming the field.
- `topic`, `mode`, `timeout`, `requestTopic`, `requestPayload`, `waitForPath`,
  `jsonPathAssertions` and `outputPaths` stay on the check.
- A check without `connectionUid` behaves exactly as today.

### Resolution

The reference is stored, never its value. It is resolved at the claim and dispatch boundary, next
to `checkjobsvc.ParamOverlay` (spec 2026-09-11-03), into an overlay laid over the stored config:

| Integration setting | Check config |
|---|---|
| `broker_url` host | `host` |
| `broker_url` port (default 1883, 8883 for `mqtts`) | `port` |
| `broker_url` scheme `mqtts` | `tls: true` |
| `username`, `password` | `username`, `password` |
| `tls_skip_verify: true` | `verifySsl: false` |

- In-process path: the overlay is merged into the claimed job's in-memory config.
- Agent path: the overlay goes into the sealed payload, like a resolved `${param:}` value, so the
  password never crosses the wire in clear. The agent and the checker need no change.
- The overlay is never written to a row. A change on the integration applies at the next run.
- A connection that is missing, disabled, of another type or of another organization gives an
  explicit `error` result ("MQTT integration not found"), never a run against an empty host.
- "Run now" and the test run of the check form resolve the same way.

The integration's `client_id`, topics, `qos` and `retain` are not used by the check. The check
keeps its own random client ID: a second session with the channel's `client_id` would make the
broker disconnect the first one.

### Guards

- Saving a check validates that `connectionUid` names an `mqtt` connection of the check's
  organization.
- Deleting an integration that checks reference answers `409 CONFLICT`, with the checks' names in
  `detail`. The dashboard shows them.
- The check's dial goes through the executing worker's egress guard as today. The integration's
  URL was already validated against the server's egress policy when it was saved.
- The runtime allow/deny policy of check types and integrations (#1411) applies unchanged.

### Limit

The integration's broker URL must pass the server's egress policy. Where that policy refuses
private addresses (the hosted service), a LAN broker cannot be an integration: such a check keeps
explicit host settings and runs on an agent. The docs say so.

### Dashboard, config-as-code, docs

- The `mqtt` check form gets a "Broker" choice: "Enter settings" (today's fields) or "Use an MQTT
  integration" (a picker of the org's `mqtt` connections, with a link to create one). Choosing the
  integration hides the host, port, credentials and TLS fields.
- `sp checks validate` accepts `connectionUid` and applies the exclusivity rule offline.
- The check export keeps `connectionUid` as is.
- `web/docs/`: the MQTT check page documents the key and the limit above; the MQTT channel page
  links to it. OpenAPI and `wiki/api-specification/` updated.

## Acceptance criteria

- [ ] An `mqtt` check with `connectionUid` and no host runs against the integration's broker, in
      roundtrip and subscribe modes, in-process and on an agent.
- [ ] Changing the integration's password changes the next run without touching the check.
- [ ] `connectionUid` with `host` (or any exclusive key) is refused at save and by
      `sp checks validate`.
- [ ] A `connectionUid` of another organization or another connection type is refused at save.
- [ ] Deleting a referenced integration answers 409 and names the checks.
- [ ] A reference that no longer resolves gives an `error` result with a clear message.
- [ ] No password in `checks.config`, in logs, or in clear on the agent wire (test on the sealed
      payload).
- [ ] The check form offers the integration picker; a Playwright spec covers it.
- [ ] Docs, OpenAPI and changelog updated.

## Out of scope

Passive listening ("no message for X"):
`specs/backlog/2026-12-13-07-mqtt-listening-through-a-broker-check.md`.
