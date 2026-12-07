# HTTP checks can keep their connection between probes

Issue #1291.

## Problem
Every HTTP probe opens a fresh connection (`req.Close = true`, spec
2026-10-12-08), so its response time includes a DNS lookup, a TCP connect and a
TLS handshake. On a distant HTTPS target this triples the response time
compared with a keep-alive client (curl with several URLs, or another monitor
that keeps its connection open), and the default 500 ms slow threshold opens
degraded incidents from path latency alone.

## Decision (Florent, 2026-12-07, on the issue)
- Opt-in per check: `reuseConnections` (boolean, default false). The default
  keeps the fresh connection and its full timing breakdown.
- Only `GET` and `HEAD`: net/http retries an idempotent request when a reused
  connection was closed by the server, not a `POST`.
- Refused with `unix_socket` and an SSH tunnel (both set up per execution).
- Period of at most 90 s, the idle timeout of the pool: enforced through a new
  `checkerdef.MaxPeriodHint`, the ceiling twin of `MinPeriodHint`, so create,
  update, config-only update, validate and config-as-code all apply it.
- Every probe on an existing pool re-resolves the host first. A lookup error or
  an answer without the connection's address drops the pool, and the probe
  dials fresh (its error and classification are the usual ones). The lookup is
  the probe's `dns_time_ms`.
- A pool lives at most 10 minutes, so the handshake and the certificate are
  still exercised.
- One pool per check (key: check UID, verifySsl, httpVersion, ipVersion,
  egress guard), thrown away after any probe that is not up. Idle pools are
  swept after 3 minutes.
- HTTP/1.1, HTTP/2 and HTTP/3. HTTP/2 uses health pings (`SendPingTimeout`
  15 s, `PingTimeout` 5 s); together with the discard after a failed probe this
  keeps the stranded-stream failure of spec 2026-09-28-04 from reaching the
  next probe. HTTP/3 keeps its QUIC connection with a 90 s idle timeout.
- Redirect hops keep closing their connection.
- Results carry `connection_reused` (1 or 0). A reused probe has no
  `connect_time_ms` / `tls_time_ms`; the result Timing card says it reused its
  connection.

## Implementation
- `checkerdef/keepalive.go`: the per-check pool, `WithCheckUID` /
  `CheckUIDFrom` (set by the check worker).
- `checkhttp/keepalive.go`: re-resolution, the trace that tells a reused
  connection from a new one, the discard, the body drain that lets a
  connection go back to the pool.
- Config, validation, JSON schema, OpenAPI, dash0 form switch, Timing card,
  docs (`features/check-types.md`, Connection reuse).

## Tests
- `checkhttp/keepalive_test.go`: one TCP connection over two probes (and two
  without the option, without a check UID, with POST), discard after a 500,
  re-dial when the address moved, HTTP/2 reuse and discard after a timeout,
  HTTP/3 reuse.
- `checkerdef/keepalive_test.go`: age cap, keys, sweep, refusal without a check
  UID or with a tunnel.
- Config round-trip and validation, the 90 s ceiling in the checks service,
  dash0 form and Timing card unit tests.
