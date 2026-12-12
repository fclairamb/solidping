---
model: opus
effort: medium
---

# MQTT checks accept broker messages of any size: a check author can exhaust a shared worker's memory

## Problem

Found by the security scan of 2026-12-12 (finding BF1).

Severity: Medium. Who can trigger it: any org member who can create or edit a check (`user` role, or a team edit right), with an MQTT check pointed at a broker they run. The impact lands on shared infrastructure: the check workers every tenant shares in SaaS, and the API node for `POST /orgs/:org/checks/test-run` (`server/internal/app/server.go:1340`) and the MCP probes.

- `server/internal/checkers/checkmqtt/checker.go:120-125` builds the paho client options without `SetMaxIncomingPacketSize`. paho v1.5.2 defaults it to 0, "no limit for backward compatibility".
- paho's `ReadPacketWithLimit` (`packets/packets.go`, called from `net.go:133`) then allocates `make([]byte, RemainingLength)` for every incoming PUBLISH before reading it. The protocol allows up to ~256 MiB per packet.
- Subscribe mode (new in #1357) makes it worse:
  - The topic may be a wildcard.
  - The callback queues up to 32 payloads (`subscribe.go:19`, `:44-49`).
  - `judgeMessage` runs `json.Unmarshal` into `any` on every queued message when `waitForPath` or `json_path_assertions` is set (`subscribe.go:111`). That costs several times the payload size in heap.
  - The loop keeps reading for the whole timeout (up to 30 s, `config/config.go:31`).
- The round-trip mode (`checker.go:198`) has the same missing cap, but each payload is dropped after one comparison, so it holds one large buffer at a time.
- Every other response-reading checker caps what it reads. For example, the HTTP checker uses `io.LimitReader(resp.Body, maxBodySize)` (`checkhttp/checker.go:671`). `truncate()` (`subscribe.go:158`) only trims the stored output, not what is read or decoded.
- Impact: one check run can make the worker allocate hundreds of MiB to several GiB. A few concurrent runs, or the per-org test-run concurrency, OOM-kill the worker or the API node, and monitoring stops for every org on it.
- Long-standing since the MQTT checker shipped. The 2026-12-11 subscribe mode amplified it.

## Proposal

1. In `connect` (`server/internal/checkers/checkmqtt/checker.go:120`), set `SetMaxIncomingPacketSize(maxIncomingPacket)`. Use a package constant of 1 MiB: device status messages, 3D printers included, are a few KiB. paho then refuses a larger packet before allocating, and the connection drops.
2. Turn the resulting error into a clear result: a `down` status with an output error that says the broker sent a message larger than the limit, rather than a bare "connection lost". Check how paho surfaces `ErrPacketTooLarge` (connection-lost handler, or token error) and map it in both modes.
3. In `judgeMessage` (`subscribe.go:100`), skip `json.Unmarshal` for a payload larger than the same limit, as defence in depth if the option is ever lost.
4. Document the limit in the MQTT check docs page (`web/docs/`), and add a CHANGELOG entry.

## Tests

- `server/internal/checkers/checkmqtt/subscribe_test.go` (the in-process broker the existing tests use):
  - Subscribe mode with `json_path_assertions`: a broker that publishes a 2 MiB payload on the topic gives a `down` result whose error names the size limit, and no 2 MiB buffer is handed to the callback. This test fails before the fix.
  - Positive control: a 900 KiB JSON payload that satisfies the assertion still gives `up`.
- Round-trip mode: the same 2 MiB publish on the test topic does not reach the callback, and the result is not `up`.
- A unit test on the client options: `connect` sets `MaxIncomingPacketSize` to the constant.

## To verify

- How paho v1.5.2 reports `ErrPacketTooLarge` to the caller with `SetAutoReconnect(false)`: as a token error, or only through the connection-lost handler. The result mapping in step 2 depends on it.
- Whether other message-protocol checkers (AMQP / RabbitMQ, Kafka, NATS, Redis pub/sub if present) read broker-sized payloads without a cap. If so, list them in the PR for a follow-up spec. Do not widen this spec.
