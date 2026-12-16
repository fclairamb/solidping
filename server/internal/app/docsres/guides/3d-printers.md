# Monitor 3D printers

> SolidPing can tell you when a print fails, using check types it already has. A printer sits on
> your local network, so run these checks from a [private location](https://solidping.io/docs/features/private-locations.md): the
> agent runs at home, next to the printer, and only sends results out.

| Printer | Check type | What it reads |
|---|---|---|
| Bambu Lab (X1, P1, A1, H2) | [MQTT](https://solidping.io/docs/features/check-types.md#mqtt), subscribe mode | the state the printer publishes over MQTT |
| Klipper (Moonraker) | [HTTP](https://solidping.io/docs/features/check-types.md#httphttps) with JSONPath assertions | `/printer/objects/query` |
| OctoPrint | [HTTP](https://solidping.io/docs/features/check-types.md#httphttps) with JSONPath assertions | `/api/job` |

Each one is in the sample picker of the create-check page: pick it, then replace the address and
the placeholders.

## Bambu Lab

In LAN mode, a Bambu Lab printer runs an MQTT broker. It publishes its state on
`device/<serial>/report`, and sends its full state when it receives a `pushall` request on
`device/<serial>/request`. Reading this state is not restricted by Bambu's authorization control,
and Developer Mode is not needed.

You need:

- the printer's IP address,
- its **access code**, on the printer screen (Settings, then Network or WLAN),
- its **serial number**, on the printer screen or in Bambu Studio.

```yaml
type: mqtt
name: Bambu Lab printer
period: 5m
config:
  host: 192.168.1.50
  port: 8883
  tls: true
  verifySsl: false          # the printer's certificate is issued to its serial number
  username: bblp
  password: ${param:bambu_access_code}
  mode: subscribe
  topic: device/01S00A000000000/report
  requestTopic: device/01S00A000000000/request
  requestPayload: '{"pushing":{"sequence_id":"0","command":"pushall"}}'
  waitForPath: $.print.gcode_state
  jsonPathAssertions:
    type: and
    children:
      - { type: assertion, path: $.print.gcode_state, operator: neq, value: FAILED }
      - { type: assertion, path: $.print.print_error, operator: eq, value: "0" }
  outputPaths:              # keep these values, not the whole 5 KB report
    - $.print.gcode_state
    - $.print.print_error
    - $.print.mc_percent
    - $.print.mc_remaining_time
    - $.print.layer_num
    - $.print.total_layer_num
    - $.print.subtask_name
    - $.print.hms
```

The check goes down when the print failed, or when the printer reports an error. That covers the
pause the printer triggers by itself on a filament runout, a clog or a spaghetti detection.
`waitForPath` skips the partial updates P1 and A1 printers send between two full states.
`outputPaths` keeps only the listed values in each result. Without it, every result stores the
whole report (about 5 KB on an A1, half of it AMS spool details).

Keep the period at 5 minutes or more: a `pushall` makes a P1 printer send its whole state, which
Bambu advises against doing often.

To also go down on any active health (HMS) notice, add
`{ type: assertion, path: "$.print.hms[0]", operator: not_exists }`. It is not in the sample
because the list also holds notices that do not stop a print.

## Klipper (Moonraker)

```yaml
type: http
name: Klipper printer
config:
  url: http://192.168.1.51:7125/printer/objects/query?print_stats&webhooks
  jsonPathAssertions:
    type: and
    children:
      - { type: assertion, path: $.result.status.webhooks.state, operator: eq, value: ready }
      - { type: assertion, path: $.result.status.print_stats.state, operator: neq, value: error }
```

`webhooks.state` is `ready` when Klipper runs normally, and `shutdown` or `error` after a fault.
`print_stats.state` is `standby`, `printing`, `paused`, `complete`, `cancelled` or `error`.

## OctoPrint

```yaml
type: http
name: OctoPrint printer
config:
  url: http://192.168.1.52/api/job
  secretHeaders:
    X-Api-Key: ${param:octoprint_api_key}
  jsonPathAssertions:
    type: and
    children:
      - { type: assertion, path: $.state, operator: not_contains, value: error, ignoreCase: true }
      - { type: assertion, path: $.state, operator: not_contains, value: offline, ignoreCase: true }
```

Create the API key in OctoPrint under Settings, then Application Keys.

## What these checks do not cover

- **A printer switched off.** An unreachable printer is down, like any other check. If you switch
  the printer off when you do not use it, put the check in a
  [maintenance window](https://solidping.io/docs/features/maintenance-windows.md) for those hours, or pause it.
- **A print stuck at the same percentage.** That needs the previous run's value, which checks do
  not keep. The printer's own detection, which pauses with an error, covers most of these cases.
