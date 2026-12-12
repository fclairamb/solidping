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
   - **Topic prefix**: `solidping` by default.
   - **QoS**: 0 (at most once) or 1 (at least once).
   - **Retain check states**: on by default, so a subscriber that connects later (Home Assistant
     after a restart) reads the current state at once.
   - **Skip TLS certificate verification**: only for an `mqtts://` broker with a self-signed
     certificate.
3. Attach the channel to your checks, like any other notification channel.

The broker host follows the [egress policy](../configuration/egress-policy.md): when private
targets are refused (the hosted service), the broker must be reachable on a public address.

## Topics

| Topic | Retained | Content |
|---|---|---|
| `<prefix>/<org>/checks/<check>/state` | yes (unless turned off) | The current state of one check |
| `<prefix>/<org>/events` | never | Every incident event, with the same JSON as the [webhook channel](../configuration/notifications.md#webhooks) |

`<org>` is the organization slug and `<check>` the check slug (its UID when it has no slug).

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
`solidping/<org>/events` for incident events, or to `solidping/<org>/checks/+/state` for the
state of every check, and parse the payload as JSON.
