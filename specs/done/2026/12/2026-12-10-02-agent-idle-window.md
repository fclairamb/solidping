# Agents declare the longest silence they want on their connection

## Source

Florent, 2026-12-10: agents that have nothing to send should exchange as little as possible on
the WebSocket. An agent declares the longest delay it accepts without any communication.
Florent then asked for it to be changeable at any point of the connection (so the Android app
can try longer and longer windows), generic, stored by the server, shown in the UI, and used for
offline detection: an agent is offline after 5 times its window. Validated on the Go agent first; the Android app (`solidping-android-agent`)
adopts it afterwards. The goal is the least possible traffic with the agents.

## What an idle agent exchanged before

Measured on an enrolled agent with no check, behind a byte-counting proxy, steady state:

- the server pinged every 25 s and the agent pinged every 25 s, whatever the traffic;
- the agent claimed every minute (the fetcher's fallback poll);
- each worker-task executor (rewrap and its verification) polled `POST /api/v1/agent/tasks/claim`
  over signed HTTP every 15 to 18 s.

## Design

- **Frame.** The agent sends, at any point of the connection:
  `{"type":"set-parameter","id":"7","name":"maxIdleSeconds","value":180}`. The server answers
  `{"type":"parameter","id":"7","name":"maxIdleSeconds","value":<applied>}`. An unknown name gets
  an error frame `UNKNOWN_PARAMETER`, a bad value `INVALID_PARAMETER`; the connection stays open.
  The frame is generic so later parameters need no new frame type. Hyphenated like every other
  frame type of the protocol.
- **Discovery.** The identity hello lists the accepted parameters with their stored values:
  `"parameters":{"maxIdleSeconds":180}` (0 when none is stored). An agent sends `set-parameter`
  only to a server that lists the name: an older server closes the connection with 4400 on any
  frame type it does not know.
- **Clamp and store.** The server clamps the value to 25 s (the legacy cadence) to 30 min, 0
  meaning none, and stores it in `agents.parameters` (copied to the agent's worker row,
  `workers.parameters`, migration 058). The column is JSON (`{"maxIdleSeconds":180}`, `jsonb` on
  Postgres) so a later parameter needs no migration; the Go side reads it into a typed struct
  (`models.AgentParameters`), so every value is validated and nothing unknown is stored. The next
  connection starts with it, and the agent
  API returns it (`maxIdleSeconds`, `offlineAfterSeconds`).
- **Go agent.** `SP_AGENT_MAX_IDLE` (duration or seconds) is the window it wants. After the hello
  it sends `set-parameter` when the stored value differs (unset means 0, which clears a stored
  window). `WSBackend.SetMaxIdle` changes it on a live connection.
- **Liveness.** An agent, or its worker row, counts as offline after max(5 min, 5 x its window)
  (`regions.LivenessWindow`). Every surface uses it: the private location monitor, region health,
  placement, region capabilities, key rotation and rewrap agent picks, the org parameter seal
  gate, and the Private Locations page, which shows the window and the offline delay.
- **Server.** With a window, the pinger only probes after a window of silence from the agent. A
  wake that finds recent traffic is a skipped probe: it still refreshes `last_seen_at` and
  re-checks revocation, it sends nothing. A new window reaches the pinger at once.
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
- **Compatibility.** An agent that never sends the frame keeps the legacy cadence and the
  5-minute liveness. An older server lists no parameters, and the agent then keeps the legacy
  cadence too (one INFO line says so).

 agent opts into.
- **Compatibility.** No header (older agents, or the variable unset) keeps the legacy cadence on
  the server. An older server echoes nothing, and the agent then keeps the legacy cadence too
  (one INFO line says so).

## Measured

See the PR. An idle agent at `4m` exchanges one claim and its answer per window, plus one task
poll per executor per window.

## Follow-ups

- One worker-task claim for all kinds per window instead of one per executor, or a hint on the
  WebSocket claim answer so an idle agent never polls the HTTP task route at all.
- The Android app sets `SP_AGENT_MAX_IDLE` once it embeds a release with this change, or drives
  `set-parameter` itself to try longer and longer windows.
- An automatic mode where the agent extends its window on its own while the link holds.
