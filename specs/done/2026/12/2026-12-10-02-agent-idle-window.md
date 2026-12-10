# Agents declare the longest silence they want on their connection

## Source

Florent, 2026-12-10: agents that have nothing to send should exchange as little as possible on
the WebSocket. An agent declares, when it connects, the longest delay it accepts without any
communication. Validated on the Go agent first; the Android app (`solidping-android-agent`)
adopts it afterwards. The goal is the least possible traffic with the agents.

## What an idle agent exchanged before

Measured on an enrolled agent with no check, behind a byte-counting proxy, steady state:

- the server pinged every 25 s and the agent pinged every 25 s, whatever the traffic;
- the agent claimed every minute (the fetcher's fallback poll);
- each worker-task executor (rewrap and its verification) polled `POST /api/v1/agent/tasks/claim`
  over signed HTTP every 15 to 18 s.

## Design

- **Request.** `SP_AGENT_MAX_IDLE` (duration or seconds) makes the agent send
  `X-Sp-Agent-Max-Idle: <seconds>` on every dial, enroll and reconnect alike. Not part of the
  reconnect signature, like the boot ID header: a forged value only changes that agent's own
  traffic.
- **Clamp and echo.** The server clamps it to 25 s (the legacy cadence) to 4 min, and echoes the
  value it applies as `maxIdleSeconds` on the identity hello. 4 min stays under the 5-minute
  worker liveness window (`regions.WorkerLivenessWindow`, the private location monitor), which the
  agent's claims keep fresh.
- **Server.** With a window, the pinger only probes after a window of silence from the agent. A
  wake that finds recent traffic is a skipped probe: it still refreshes `last_seen_at` and
  re-checks revocation, it sends nothing.
- **Agent.** With a window from the server, the agent:
  - claims at 90% of the window (never more often than the legacy minute), so its claim is what
    keeps the link observed and the server never needs to ping;
  - pings only after 1.5 windows without hearing from the server (any frame, ping or pong), with a
    timeout of half a window capped at 30 s, which still detects a half-open link within two
    windows;
  - polls worker tasks once per window instead of every 15 s.
- **Latency.** New checks still reach the agent at once (the server pushes `jobs-available`) and
  the claim's next-eligible hint still drives scheduled jobs. A missed hint or a new worker task
  can wait up to one window: the trade an agent opts into.
- **Compatibility.** No header (older agents, or the variable unset) keeps the legacy cadence on
  the server. An older server echoes nothing, and the agent then keeps the legacy cadence too
  (one INFO line says so).

## Measured

See the PR. An idle agent at `4m` exchanges one claim and its answer per window, plus one task
poll per executor per window.

## Follow-ups

- One worker-task claim for all kinds per window instead of one per executor, or a hint on the
  WebSocket claim answer so an idle agent never polls the HTTP task route at all.
- The Android app sets `SP_AGENT_MAX_IDLE` once it embeds a release with this change.
- A window beyond 4 minutes needs the liveness windows (worker, private location) to follow the
  agent's window.
