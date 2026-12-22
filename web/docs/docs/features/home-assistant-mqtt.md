---
sidebar_position: 11.7
title: Home Assistant and Node-RED (MQTT)
---

# Home Assistant and Node-RED via MQTT

The MQTT notification channel publishes the state of your checks and every incident event to an
MQTT broker. Home Assistant, Node-RED, n8n and anything else that speaks MQTT can then react to
them: turn a light red when the internet is down, restart a device, send a message through your
own automations.

## Set up the channel

1. Go to **Integrations**, then **New integration**, and pick **MQTT**.
2. Fill in:
   - **Broker URL**: `mqtt://broker.example.com` or `mqtts://broker.example.com` (TLS). The port
     defaults to 1883 for `mqtt://` and 8883 for `mqtts://`.
   - **Username** and **Password**, if your broker asks for them. The password is stored
     encrypted and never shown again.
   - **State topic** and **Events topic**: the topic templates, see [Topics](#topics). Leave them
     empty for the defaults.
   - **QoS**: 0 (at most once) or 1 (at least once).
   - **Retain check states**: on by default, so a subscriber that connects later (Home Assistant
     after a restart) reads the current state at once.
   - **Skip TLS certificate verification**: only for an `mqtts://` broker with a self-signed
     certificate.
3. Attach the channel to your checks, like any other notification channel.

The broker host follows the [egress policy](../configuration/egress-policy.md): when private
targets are refused (the hosted service), the broker must be reachable on a public address.

## Topics

| Setting | Default | Retained | Content |
|---|---|---|---|
| State topic | `solidping/$org/checks/$check_slug/state` | yes (unless turned off) | The current state of one check |
| Events topic | `solidping/$org/events` | never | Every incident event, with the same JSON as the [webhook channel](../configuration/notifications.md#webhooks) |

Both are templates. The variables, usable in either:

| Variable | Replaced by |
|---|---|
| `$org` | the organization slug |
| `$check_slug` | the check slug (its UID when it has no slug) |
| `$check_id` | the check UID |

The state topic must contain `$check_slug` or `$check_id`, so each check has its own retained
topic. Prefer `$check_id` for automations: renaming a check changes its slug, which moves its state
topic and leaves the old retained message on the broker, while the UID never changes. With a
single organization, `$org` can go: `solidping/checks/$check_id/state`. No template may contain
`+`, `#` or an empty level (`a//b`, a leading or trailing `/`).

### State topic

The state is published when an incident changes it:

| Event | State |
|---|---|
| An outage opens, reopens or escalates | `down` |
| A degradation opens | `degraded` |
| The incident is resolved | `up` |
| The incident closed because the check was deleted or disabled | `unknown` |

Acknowledgments, comments and reminders do not change the state. SLO burn alerts and declared
incidents are not about the state of one check, so they only go to the events topic.

```json
{
  "state": "down",
  "checkUid": "0193c1a2-...",
  "checkSlug": "api-health",
  "checkName": "API health",
  "checkType": "http",
  "incidentUid": "0193c1b7-...",
  "event": "incident.created",
  "since": "2026-12-12T10:00:00Z",
  "timestamp": "2026-12-12T10:00:03Z"
}
```

`since` is when the check entered that state: the start of the incident for `down` and
`degraded`, its resolution for `up`.

### Events topic

Each message is the webhook payload: `type` (`incident.created`, `incident.resolved`,
`incident.escalated`, `incident.reopened`, `incident.acknowledged`, `incident.unacknowledged`,
`incident.comment`, `incident.reminder`), `timestamp`, and `data` with the incident and the check.

## Home Assistant

:::tip
Without a broker, use the [Home Assistant integration](./home-assistant.md): it creates the entities for you.
:::

With the [MQTT integration](https://www.home-assistant.io/integrations/mqtt/) set up on the same
broker, add a binary sensor per check in `configuration.yaml`:

```yaml
mqtt:
  binary_sensor:
    - name: "API health"
      unique_id: solidping_api_health
      state_topic: "solidping/acme/checks/api-health/state"
      value_template: "{{ value_json.state }}"
      payload_on: "down"
      payload_off: "up"
      device_class: problem
      json_attributes_topic: "solidping/acme/checks/api-health/state"
```

The sensor is `on` (problem) while the check is down. Use it as the trigger of an automation, or
show it on a dashboard.

## Node-RED and n8n

Subscribe an **mqtt in** node (Node-RED) or an **MQTT Trigger** node (n8n) to
`solidping/<org>/events` for incident events, or to `solidping/<org>/checks/+/state` (with the
default templates) for the
state of every check, and parse the payload as JSON.
