# MQTT subscribe mode, and 3D printer monitoring

## Source

Florent, 2026-12-10: "Do you think there's something to do about 3D printers like bambulab ones?
Something to monitor around them?", then "perfect, let's go that way" on the proposal below.

## Why

Homelab users run 3D printers on their LAN and want to know when a print fails. Three families
cover most of them:

- **Bambu Lab** (X1, P1, A1, H2): the printer runs an MQTT broker on port 8883 (TLS, certificate
  signed by the Bambu CA with the serial number as CN, so hostname verification fails on an IP).
  User `bblp`, password the LAN access code shown on the printer. The printer publishes its state
  on `device/<serial>/report`; publishing `{"pushing":{"sequence_id":"0","command":"pushall"}}` on
  `device/<serial>/request` makes it send the full state (P1 and A1 otherwise send only deltas).
  Bambu's 2025 authorization control does not restrict the status push: "Sending status
  information from the printer (e.g., MQTT status push for tools like HomeAssistant)" is listed
  as unaffected. Developer Mode is not needed.
- **Klipper / Moonraker**: `GET /printer/objects/query?print_stats&webhooks`, JSON.
- **OctoPrint**: `GET /api/job` with `X-Api-Key`, JSON.

Moonraker and OctoPrint need no code: the `http` check and its `jsonPathAssertions` already cover
them. Bambu needs the `mqtt` check to read a device's own messages, which it cannot do today (it
only does a publish/subscribe round trip on a test topic, and always verifies TLS).

Uptime Kuma's MQTT monitor reads a topic and checks the message, so this also helps migrations.

## Design

### `mqtt` check: `mode: subscribe`

New config keys (camelCase), all optional:

| Key | Meaning |
|---|---|
| `mode` | `roundtrip` (default, today's behaviour) or `subscribe` |
| `requestTopic` | subscribe mode: topic to publish `requestPayload` on, after subscribing |
| `requestPayload` | subscribe mode: payload published on `requestTopic` (max 64 KB) |
| `waitForPath` | subscribe mode: JSONPath; messages that are not JSON or lack this path are skipped |
| `jsonPathAssertions` | subscribe mode: the assertion tree of the `http` check, applied to the message |
| `verifySsl` | `false` skips TLS certificate verification (default verifies), both modes |

Subscribe mode: connect, subscribe to `topic` (wildcards allowed in this mode), publish the request
if set, then wait for the first accepted message until the timeout.

- No accepted message before the timeout: `timeout`, "no matching message received on <topic>".
- Assertions set and the message is not JSON: `down`.
- Assertions fail: `down`, the evaluated tree under `json_path_assertions` (same as `http`).
- Otherwise `up`. Output carries `messageTopic` and the payload (`message`, capped at 8 KB);
  metric `message_wait_ms`.

Retained messages count, which is what IoT devices that retain their state want.

`requestTopic` must not contain wildcards. The subscribe-only keys are refused in roundtrip mode.
The assertion parser and serializer of `checkhttp/config` are exported for reuse (as `checkhealth`
already reuses the HTTP config).

### Samples and docs

- `mqtt` sample "Bambu Lab printer": port 8883, TLS, `verifySsl: false`, user `bblp`, topic
  `device/<serial>/report`, the `pushall` request, `waitForPath: $.print.gcode_state`, down when
  `$.print.gcode_state` is `FAILED` or `$.print.print_error` is not `0`. Period 5 minutes:
  `pushall` is heavy on P1 printers.
- `http` samples for Moonraker and OctoPrint.
- Docs page `features/3d-printers.md`: the three recipes, why they run from a private-location
  agent (printers are on the LAN), and what is not covered.

Bambu firmware already pauses on filament runout, clogs and spaghetti detection, and reports it in
`print_error`, which covers most real failures. The `hms` list is documented as an optional extra
assertion (`$.print.hms[0]` not_exists): it also holds non-fatal notices, so it is not a default.

## Out of scope

- **Offline as an alert by default**: a printer switched off at night would alert every night.
  An unreachable broker is down, as for any check; the docs say so.
- **"Stuck at the same percentage"**: needs state carried between runs, which no check has.
- **Bambu cloud MQTT**: avoids the agent, but rests on an unofficial token flow.
- A dedicated `bambu` check type: the generic mode plus a sample covers it.
