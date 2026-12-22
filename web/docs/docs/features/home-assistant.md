---
sidebar_position: 11.6
title: Home Assistant integration
---

# Home Assistant integration

The [SolidPing integration](https://github.com/solidping/home-assistant) brings your checks into Home Assistant as
entities, updated the moment something goes down, and lets SolidPing alert you when Home Assistant itself goes offline.
It connects to the hosted service or to your own server, and needs Home Assistant 2026.10 or later.

## Install

1. [Open the integration in the Marketplace](https://my.home-assistant.io/redirect/marketplace_repository/?owner=solidping&repository=home-assistant&category=integration) of your Home Assistant and select **Install**. By hand:
   **Settings > Marketplace > Add from link**, with `https://github.com/solidping/home-assistant`.
2. Restart Home Assistant if it asks for it.
3. [Add the integration](https://my.home-assistant.io/redirect/config_flow_start/?domain=solidping), or go to **Settings > Devices & services > Add integration > SolidPing**, and give the
   address of your server.
4. SolidPing opens in your browser: pick the organization and click **Approve**.

Home Assistant 2026.10 has no Marketplace: use [HACS](https://www.hacs.xyz/) there, and add the same address in
**Custom repositories** with the type **Integration**.

Add the integration once per organization.

The approval creates an API token in your account, valid 90 days or for the duration you choose when approving (since
v0.74). When it expires, Home Assistant asks you to approve again. You can
also create a token yourself, in your account's **Tokens** page, and enter it in the form.

## What you get

- For each check: whether it is up, its status, its response time, its uptime, and a switch that pauses it.
- For the organization: the number of checks down and of open incidents, and an event when an incident is opened,
  acknowledged or resolved.
- Two actions, `solidping.start_maintenance` and `solidping.end_maintenance`, to work on something without an alert.
- A [heartbeat check](./check-types.md#heartbeat) that Home Assistant pings every minute, if you ask for it during the
  setup. It only helps when SolidPing runs somewhere else than Home Assistant.

A viewer's token is enough to read. Pausing checks, maintenance windows and the heartbeat need the user role.

Updates come through the [live update WebSocket](./live-updates.md), which Home Assistant opens: nothing has to be
exposed to the internet.

## Or MQTT

If you already run an MQTT broker, SolidPing can also [publish the state of your checks to it](./home-assistant-mqtt.md).
That way needs no integration, but a sensor to declare per check, and it only carries states and incidents.
