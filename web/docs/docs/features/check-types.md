---
sidebar_position: 1
title: Check Types
---

# Check Types

SolidPing supports **50 check types** across multiple categories for monitoring your services. Each check type has specific configuration options and validation capabilities.

<!--
  Keep this number equal to the number of `###` sections above "Common Options"
  on this page. `GET /api/v1/check-types` returns 42; the extra one is `sleep`
  ("Sleep for a fixed duration (synthetic/testing)"), which is a testing type
  rather than a monitoring capability and is deliberately not documented here.
  So: API count minus the synthetic types = the number in the sentence above.
  It drifted to 39 while every section below stayed correct, and the marketing
  site was left looking as though it were inflating a number it had right.
-->

To hand someone a link that opens the create form with a check already filled in, see
[Share pre-filled check links](../guides/prefill-check-links.md).

## Network Checks

### HTTP/HTTPS {#httphttps}

Monitor web services, APIs, and websites.

**URL Format:**
```
http://example.com/path
https://api.example.com/health
```

| Option | Description | Example |
|--------|-------------|---------|
| URL | The endpoint to check | `https://api.example.com/health` |
| Method | HTTP method, `GET` by default | `GET`, `POST`, `PUT`, `PATCH`, `DELETE`, `HEAD`, `OPTIONS`, `QUERY` |
| Timeout | Request timeout | `30s` |
| Expected Status | Status code to expect. Any 2xx when unset (`2XX`) | `200`, `2XX` (wildcard) |
| HTTP version | Protocol the target must answer over (`httpVersion`): `1.1` (default), `2` or `3`. See **Protocol** below | `2` |
| Expected final URL | URL the redirect chain must end on (`expectedFinalUrl`). See **Redirects** below | `https://www.acme.com/` |
| Reuse connections | Keep the connection open between probes (`reuseConnections`). See **Connection reuse** below | `true` |
| Headers | Custom request headers | `Authorization: Bearer token` |
| Body | Request body, sent with any method | `{"key": "value"}` |
| Response assertions | Assert on the response body — see [Response assertions](#response-assertions) below | `bodyAssertions`, `json_path_assertions`, `body_expect` |
| Tunnel | Dial through a [tunnel check](./tunnels.md): an SSH bastion or a SOCKS5 proxy, possibly chained | An `ssh` check with `expected_fingerprint` set, or a `socks5` check |
| Basic Auth | Username and password — stored encrypted at rest | `user:password` |
| Custom User-Agent | Override the default user-agent | `SolidPing/1.0` |
| Generated values | A fresh value per run in the URL, a header or the body, to get past a CDN cache. See [Generated values](./config-as-code.md#generated-values) | `?cb=${var:timestamp}` |

**Status Code Matching:**
- Exact match: `200`, `201`, `404`
- Wildcard: `2XX` (any 2xx status), `5XX` (any 5xx status)
- Unset: any 2xx response

**QUERY method:** `QUERY` is sent with the request body attached, exactly like
`POST`, and is treated like `POST` for redirects (a 307/308 re-sends the
method and body; 301/302/303 behave the same as they do for any other
non-`GET`/`HEAD` method).

**Protocol:** by default checks speak HTTP/1.1, even when the target offers HTTP/2. A probe that times out closes its connection, so the next
probe opens a fresh one instead of waiting on a stalled connection until the
operating system gives up on it (up to ~15 minutes). Every probe opens a fresh
connection and closes it afterwards, so each result includes DNS, connect and
TLS time whatever the check period (see [Timing breakdown](#http-timing)).

**Connection reuse:** with `reuseConnections: true`, a check keeps its
connection open between probes, like a browser or `curl` with several URLs. Its
response time then measures the request itself (mostly time to first byte), not
a DNS lookup, a TCP connect and a TLS handshake on every probe, which can triple
it on a distant target. Keep it off when the setup time is what you want to
watch.

- Every probe still resolves the host. When the lookup fails, or the open
  connection's address is no longer in the answer, the connection is dropped
  and the probe opens a fresh one, so a broken DNS record or a failover shows
  on the next probe.
- A connection is replaced at least every 10 minutes, so the TLS handshake and
  the certificate are still checked regularly, and after any probe that is not
  up (error, timeout, failed assertion).
- Each check has its own connection, never shared with another check.
- It works over HTTP/1.1, HTTP/2 (with health pings) and HTTP/3. Redirect hops
  still open and close their own connection.
- Only `GET` and `HEAD` can reuse a connection: when a server closes an idle
  connection, a `GET` is retried on a new one, a `POST` would fail. It is
  refused with `unix_socket` and an SSH tunnel, and the check period must be
  90 seconds or less: an idle connection is closed after 90 seconds, so a
  longer period would have nothing to reuse.
- Each worker keeps its own connection, so a check running from several
  workers in turn reuses less.
- The first probe after a restart, a config change or a dropped connection
  opens a connection as usual.

**Redirects:** redirects are followed by default (`followRedirects`, up to 10 hops). Set it to `false` to assert on the first response instead. `redirectHostPolicy: same-host` fails the check when a hop leaves the previous hop's host. Every followed hop is listed in the `redirect_chain` output. `secretHeaders` are only sent to the URL's own host: a hop to another host drops them, and their names (never values) appear in `redirect_dropped_secret_headers`. A plain `headers` entry holding a `${param:…}` or `${env:…}` reference (`X-Api-Key: ${param:api-key}`) is treated the same way: on a hop to another origin, a header whose value contains the resolved value is dropped and listed there too. A hop to another origin (another host or port, or an https → http downgrade) never carries `Referer`, which would repeat the previous URL and its query string. A 307 or 308 that would resend the request `body` is followed only within the origin: to another origin the check stops at the redirect response and reports `redirect_body_withheld: true`.

**Unix socket:** set `unix_socket` (or use the URL `http+unix:///run/app/app.sock:/health`) to send the request through a local [Unix socket](#unix-sockets), like `curl --unix-socket /run/app/app.sock http://localhost/health`. The `url` stays required: its path and query are the request and its host is the `Host` header. Every assertion applies unchanged. Only redirects staying on the `url` host are followed. `https` URLs, an IP version, `httpVersion` other than 1.1 and SSH tunnels are refused.

`expectedFinalUrl` asserts where the chain ends, so `http://acme.com` redirecting to a login or parking page no longer reads as up. The match is exact after normalisation: scheme and host are lowercased, `:80` (http) and `:443` (https) are dropped, an empty path becomes `/`, and the fragment is ignored. Path and query are compared as sent (`/x` and `/x/` differ, so do `?a=1&b=2` and `?b=2&a=1`). It is checked before the body assertions. On a mismatch the error reads `expected final URL "...", got "..."` and the raw URL of the last request is in `final_url`. It cannot be combined with `followRedirects: false`, nor with `redirectHostPolicy: same-host` and a different host.

Set `httpVersion` to verify that the target still speaks a newer protocol, for
example after a CDN, ingress or proxy change:

| `httpVersion` | What the probe does |
|---|---|
| `1.1` (default, omitted) | HTTP/1.1, pooled connections, as above |
| `2` | HTTP/2 only: `h2` over TLS for `https://`, `h2c` with prior knowledge for `http://` |
| `3` | HTTP/3 over QUIC (UDP). No fallback to TCP: a blocked UDP path fails the check |

If the server answers over another version, or refuses the forced one at the
handshake, the check goes down with `expected HTTP/2, got HTTP/1.1` (or
similar). HTTP/2 and HTTP/3 probes open a fresh connection every time and close
it afterwards. `httpVersion: "3"` is rejected on a check that uses an
[tunnel](./tunnels.md): the tunnel only carries TCP.

Every result that got a response records the negotiated protocol under
`http_protocol` (`HTTP/1.1`, `HTTP/2.0`, `HTTP/3.0`), up or down, and the
response's `Alt-Svc` header under `alt_svc` when the server sends one. That
shows whether HTTP/3 is advertised before you force it.

```yaml
type: http
url: https://www.acme.com/
httpVersion: "2"
```

**Copy as cURL:** the check's more-actions menu and the failure details card of
an incident have a **Copy as cURL** action. It builds a `curl` command that
replays the probe: method, URL, headers, body, redirects, TLS verification, HTTP
version and timeout. Secrets are never included: Basic Auth becomes
`$SOLIDPING_BASIC_AUTH` (export it as `user:pass`), and secret headers are
replaced by a comment, so add them yourself with `-H`. `${param:...}` and
`${env:...}` references stay literal and must be replaced before running. The
default SolidPing User-Agent is not reproduced.

**Basic Auth storage:** you still enter a username and a password in the form,
but the pair is stored as a single encrypted credential (a reserved `basicAuth`
config key) — both halves are protected, not just the password. The dashboard
never gets the credential back: an existing one renders as
`•••• (encrypted — enter new values to replace)`, and editing anything else on
the check leaves it (and any secret headers) untouched. To change it, retype
**both** fields; to remove it, click **Remove basic auth** next to the stored
credential and save. Stored secret headers render as one encrypted placeholder
too: **Remove secret headers** clears every stored secret header. On a
browser-sealed check, click **Replace** first; stored secrets are cleared
together unless you retype the others. Checks written before this change keep
working and fold into the new shape the next time they are saved.

**Examples:**

```yaml
# Basic health check
url: https://api.example.com/health
method: GET
expected_status: 200
timeout: 10s

# API with authentication
url: https://api.example.com/v1/users
method: GET
headers:
  Authorization: Bearer your-token
  Accept: application/json
expected_status: 200
body_expect: '"users":'

# POST request
url: https://api.example.com/webhook
method: POST
headers:
  Content-Type: application/json
body: '{"test": true}'
expected_status: 200

# ASP.NET Core health endpoint — a bare word as text/plain
url: https://api.acme.com/health
method: GET
expected_status_codes: ["2XX"]
bodyAssertions:
  type: assertion
  operator: eq
  value: Healthy
  ignoreCase: true
```

#### Response assertions {#response-assertions}

A check that only looks at the status code reports a **degraded** service as up:
plenty of health endpoints answer `200` while telling you, in the body, that
they are unwell. Three assertion families cover that, and they can be combined
on one check — all of them must pass for the check to be up.

##### Body assertions (`bodyAssertions`)

Treats the response body as plain text. This is the one to reach for on a
`text/plain` endpoint, and the only one that does **exact** equality.

```yaml
url: https://api.acme.com/DictionaryApi/health
expected_status_codes: ["2XX"]
bodyAssertions:
  type: assertion
  operator: eq
  value: Healthy
  ignoreCase: true
```

| Field | Description |
|---|---|
| `type` | `assertion` for a single test, or `and` / `or` for a group with `children` |
| `operator` | `eq`, `neq`, `contains`, `not_contains`, `regex` |
| `value` | What to compare the body against |
| `ignoreCase` | `true` compares without regard to case (and folds the regex) |

**Whitespace:** `eq` and `neq` compare against the body with leading and
trailing whitespace removed, so an endpoint returning `"Healthy
"` still
matches `eq: Healthy`. `contains`, `not_contains` and `regex` see the body
exactly as it arrived.

`exists`, `not_exists` and the numeric comparisons are rejected here: a raw
body always exists, so accepting them would build an assertion that can never
fail.

Groups nest, so "healthy or degraded, but never containing a stack trace" is:

```yaml
bodyAssertions:
  type: and
  children:
    - type: or
      children:
        - { type: assertion, operator: eq, value: Healthy, ignoreCase: true }
        - { type: assertion, operator: eq, value: Degraded, ignoreCase: true }
    - { type: assertion, operator: not_contains, value: "at System." }
```

##### JSONPath assertions (`json_path_assertions`)

Parses the body as JSON and tests one value plucked out of it with a
[JSONPath](https://goessner.net/articles/JsonPath/) expression. Same node
shape, plus a `path`, and with the full operator list: `eq`, `neq`, `gt`,
`gte`, `lt`, `lte`, `contains`, `not_contains`, `regex`, `exists`,
`not_exists`. `ignoreCase` applies to the textual ones.

```yaml
url: https://status.acme.com/api/v2/status.json
expected_status_codes: ["2XX"]
json_path_assertions:
  type: and
  children:
    - { type: assertion, path: "$.status.indicator", operator: eq, value: none }
    - { type: assertion, path: "$.uptime", operator: gt, value: "0" }
```

A body that is not valid JSON fails the check rather than being skipped.

##### Header assertions (`headerAssertions`)

The same assertion tree, tested against the response headers. A leaf's `path`
is the header name, matched case-insensitively. No body is read.

| Operator | Passes when | Header absent |
|---|---|---|
| `eq`, `contains`, `regex` | any header line matches | fails (`header not found`) |
| `neq`, `not_contains` | no header line matches | passes |
| `exists` | the header is sent | fails |
| `not_exists` | the header is not sent | passes |

- `exists` and `not_exists` take no `value`. Numeric operators are rejected.
- A repeated header (two `X-Acme` lines) is tested line by line, never split on commas.
- `ignoreCase` applies to `eq`, `neq`, `contains`, `not_contains` and `regex`.
- The reported actual value joins the lines with `, `. For sensitive headers (`Set-Cookie`, `Authorization`, names containing token, key or secret) it is `[redacted]`, but the comparison still uses the real value.
- It runs after `headers_pattern`. Both can be set on one check.

```yaml
url: https://www.acme.com
headerAssertions:
  type: and
  children:
    - { type: assertion, path: X-Powered-By, operator: not_exists }
    - { type: assertion, path: Cache-Control, operator: not_contains, value: no-store }
    - { type: assertion, path: Content-Type, operator: eq, value: application/json, ignoreCase: true }
```

##### The flat matchers

Older, simpler and still supported. They are what the importers map foreign
conditions onto, so they are not going anywhere.

| Key | Meaning |
|---|---|
| `body_expect` | Substring that must appear in the body |
| `body_reject` | Substring that must **not** appear |
| `body_pattern` | [RE2](https://github.com/google/re2/wiki/Syntax) regex the body must match |
| `body_pattern_reject` | RE2 regex the body must **not** match |
| `headers_pattern` | Map of response header name to an RE2 regex; every one must match. For absent, not-contains or case-insensitive checks use [`headerAssertions`](#header-assertions-headerassertions) |

`body_expect` is a **substring** match, which is why `bodyAssertions` exists:
`body_expect: HEALTHY` also matches a body of `UNHEALTHY`, and reports a dead
service as up.

#### Timing breakdown {#http-timing}

Every HTTP result records where its time went, as float milliseconds in the
result metrics. A phase that did not happen writes no key (never `0`).

| Metric | Meaning | Absent when |
|---|---|---|
| `dns_time_ms` | Name lookup | The host is an IP literal, the check is tunneled, or the transport does not report it |
| `connect_time_ms` | TCP connect (Happy Eyeballs races count as wall time) | The connection never came up |
| `tls_time_ms` | TLS handshake | The URL is `http://` or the handshake failed |
| `ttfb_time_ms` | Request written to first response byte, the server's time as seen by the client | No response byte arrived (timeout) |
| `download_time_ms` | End of headers to end of the body read | The probe does not read the body (no body assertion, no failure capture) |
| `redirect_time_ms` | Probe start to the start of the final hop | No redirect was followed |
| `connection_reused` | `1` when the probe rode a connection an earlier probe opened (so no `connect_time_ms` or `tls_time_ms`), `0` when it opened one | The check does not set `reuseConnections` |

- After a redirect, DNS, connect, TLS, TTFB and download describe the **final
  hop**. `redirect_time_ms` covers the earlier hops. The result duration stays
  the total of all hops.
- The result duration (response time) ends when the headers arrive, so
  `download_time_ms` sits outside it.
- Because each probe opens a fresh connection, a check running more often than
  every 90 seconds now includes connect and TLS time in its response time. This
  costs one handshake per probe on the target. `reuseConnections` (see
  **Connection reuse** above) changes that: a probe on a reused connection
  has no connect or TLS phase, and its DNS phase is the lookup it runs to
  check the connection's address. The chart then shows those phases only for
  the probes that opened a connection.
- `httpVersion: "3"` reports only the phases the QUIC transport traces, so
  some keys may be missing.
- Health checks do not record these metrics.

The result page shows them as a Timing card, and the check page has a Timing
chart view with the per-bucket averages.

### TCP {#tcp}

Monitor TCP services like databases, message queues, and custom services.

**URL Format:**
```
tcp://hostname:port
tcps://hostname:port  # With TLS
```

| Option | Description | Example |
|--------|-------------|---------|
| Host | Target hostname | `db.example.com` |
| Port | Target port | `5432` |
| TLS | Enable TLS/SSL | `true` / `false` |
| Timeout | Time budget for the **whole** exchange: connect, TLS, send and wait for the reply | `10s` |
| `send_data` | Payload to send once connected (after the TLS handshake for `tcps`) | `PING\r\n` |
| `send_encoding` | How `send_data` becomes bytes: `text` (default), `escaped`, `hex` | `escaped` |
| `expect_data` | Substring the reply must contain | `+PONG` |
| `expect_encoding` | How `expect_data` becomes bytes: `text` (default), `escaped`, `hex` | `hex` |
| `expect_pattern` | [RE2](https://github.com/google/re2/wiki/Syntax) regex the reply must match | `^220 .* ESMTP` |
| Tunnel | Dial through a [tunnel check](./tunnels.md) (SSH bastion or SOCKS5 proxy) — the hostname is resolved on the far side | An `ssh` check with `expected_fingerprint` set, or a `socks5` check |
| `socket` | Connect to a local [Unix socket](#unix-sockets) instead of a host and port (or `unix:///run/app/app.sock` as the URL). Not with `host`, `port` or TLS | `/run/app/app.sock` |

### UDP {#udp}

Check a UDP service by sending it something and asserting the answer.

**URL Format:**
```
udp://hostname:port
```

| Option | Description | Example |
|--------|-------------|---------|
| Host | Target hostname | `dns.example.com` |
| Port | Target port | `53` |
| Timeout | Time budget for the **whole** exchange: connect, send and wait for the reply | `10s` |
| `send_data` | Datagram to send | `5350 0100 0001 ...` |
| `send_encoding` | How `send_data` becomes bytes: `text` (default), `escaped`, `hex` | `hex` |
| `expect_data` | Substring the reply must contain | `53508180` |
| `expect_encoding` | How `expect_data` becomes bytes: `text` (default), `escaped`, `hex` | `hex` |
| `expect_pattern` | [RE2](https://github.com/google/re2/wiki/Syntax) regex the reply must match | `^[\x1c\x24]` |

:::caution A UDP check with no expectation proves almost nothing
UDP has no handshake. A datagram sent into the void succeeds whether or not
anything is listening, so a UDP check **without** `expect_data` or
`expect_pattern` can only ever fail on an ICMP port-unreachable. Always set an
expectation.
:::

### Send a payload and wait for a reply {#send-and-expect}

Completing a TCP handshake proves a firewall forwards the port, not that the
service behind it works. `tcp` and `udp` checks can send a payload and require
an answer — which is what actually proves the service is alive.

**Redis over TCP** — send `PING`, require `+PONG`:

```yaml
host: redis.example.com
port: 6379
send_data: 'PING\r\n'
send_encoding: escaped
expect_pattern: '^\+PONG'
```

**DNS over UDP** — send a real query for `example.com A` and require an answer
carrying the same transaction ID, with `RCODE 0`:

```yaml
host: 8.8.8.8
port: 53
send_encoding: hex
send_data: "5350 0100 0001 0000 0000 0000 07 6578616d706c65 03 636f6d 00 0001 0001"
expect_encoding: hex
expect_data: "53508180"
```

How it behaves:

- **Encodings.** `text` sends the string byte-for-byte (the default, so nothing
  stored before encodings existed changes meaning). `escaped` decodes the C-style
  escapes `\r`, `\n`, `\t`, `\0`, `\\` and `\xNN` — the only way to express a CRLF
  in a form field. `hex` decodes hex digits, whitespace ignored.
- **Both expectations apply.** `expect_data` and `expect_pattern` may both be
  set; the reply must satisfy both.
- **The reply is read until it matches**, not once. A banner split across two
  segments, or an answer that arrives after a greeting, matches — up to a 4 KB
  cap on the reply. Matching runs on the whole buffer; the `received_data`
  output field is capped at 1 KB and rendered with `\xNN` escapes when the reply
  is not valid UTF-8.
- **Silence is a `Timeout`**, not a `Down`: a port that accepts a connection and
  then says nothing is a distinct failure, reported as
  `no matching reply within 10s (0 bytes received)`.
- A payload with **no** expectation keeps its old meaning: the reply is read once
  for diagnostics and silence is not a failure.
- A **raw byte above `0x7F`** is not valid UTF-8 and cannot be written as `\xNN`
  in `expect_pattern` — assert it with a hex `expect_data` instead.

### ICMP (Ping) {#icmp-ping}

Check host availability using ICMP echo requests.

**URL Format:**
```
ping://hostname
icmp://hostname
```

| Option | Description | Default |
|--------|-------------|---------|
| Host | Target hostname or IP | - |
| Count | Number of packets (1 to 600). The check is up when at least one reply arrives, unless a limit below is set | `1` |
| Interval | Time between packets (10ms to 60s) | `1s` |
| Timeout | How long to wait for each packet's reply (up to 30s) | `5s` |
| Packet size (`packet_size`) | Echo payload in bytes (0 to 65507). `0` sends 56 bytes, like `ping` | `56` |
| TTL (`ttl`) | Maximum hops (1 to 255). A packet that runs out of hops counts as lost, and the error names the router that dropped it (on unprivileged Linux sockets it is a plain lost packet) | OS default |
| Max packet loss (`max_packet_loss_percent`) | Highest tolerated loss, 0 to 100. A burst losing more than this is **down**. `0` means any loss is down. Needs a `count` of 10 or more to be meaningful: with 1 packet, loss is 0% or 100% | none |
| Max average round trip (`max_avg_rtt_ms`) | Highest tolerated average round trip in ms (above 0, up to 30000). A burst averaging more is **down** | none |

Both limits are strict (a value equal to the limit is up) and only apply when at least one reply came back; total loss is always down. When a limit is breached, the failure reason says which one, for example `packet loss 40% > 20%`. For a softer, notify-only signal on latency, use `slow_threshold_ms`.

:::note Permissions
ICMP checks may require elevated permissions on some systems. The official Docker image needs no flag: it opens an unprivileged socket when the host allows it, and otherwise its binary raises its own `CAP_NET_RAW` file capability at start. See [below](#icmp) for the two cases where it cannot.
:::

#### Workers that cannot open an ICMP socket {#icmp}

A worker opens an unprivileged datagram ICMP socket (needs its group inside `net.ipv4.ping_group_range`) or a raw one (needs `CAP_NET_RAW`). At start it probes both and reports an `icmp` capability. A region whose workers all report no `icmp` is skipped by automatic placement, the check form warns when you pin such a region, and a worker that cannot ping does not claim ICMP jobs. If a check still fails with `this worker cannot open an ICMP socket`, allow unprivileged ping sockets with `--sysctl net.ipv4.ping_group_range="0 2147483647"` (Docker; `sysctls` in Compose and Kubernetes). The official image only lacks ICMP when `NET_RAW` is dropped (`--cap-drop=ALL`, restricted pods) or privilege escalation is blocked (`--security-opt no-new-privileges`, `allowPrivilegeEscalation: false`), because both disable the binary's file capability; the sysctl covers both. Granting `NET_RAW` alone does not help a non-root container. On fly.io run the agent as root (see `deploy/fly/README.md`).

### DNS {#dns}

Verify DNS resolution and record values.

**URL Format:**
```
dns://resolver/domain?type=A
dns://8.8.8.8/example.com?type=MX
```

| Option | Description | Example |
|--------|-------------|---------|
| Resolver | DNS server to query | `8.8.8.8`, `1.1.1.1` |
| Domain | Domain to resolve | `example.com` |
| Type | Record type | `A`, `AAAA`, `MX`, `TXT`, `CNAME`, `NS`, `SOA`, `CAA` |
| Expected | Expected values | `93.184.216.34` |
| Detect changes (`detect_changes`) | Report any record added or removed since a captured baseline | `true` |
| On change (`on_change`) | Status when the records changed: `down` (default) or `warning` | `warning` |

**Change detection.** With `detect_changes: true`, the first successful run of each region stores its answer in `baseline` (region to values). Every later run compares the full answer with it, and any added or removed value is reported on the check page and in the result's `changes` output. Values are compared lower-cased, without a trailing dot, deduplicated and sorted (TXT keeps its case). Each region has its own baseline, because GeoDNS answers differ by region.

The check goes back up when the old records come back. To accept new records, click **Accept current records** on the check page, or PATCH the check with `baseline: {}`: every region runs right away and captures the current answer. A PATCH or `sp apply` that omits `baseline` keeps the stored one.

Watching `NS` records is the most useful setup: a changed delegation is the classic sign of a hijacked or expired domain. `A` and `AAAA` records behind a load balancer or CDN rotate, so use `on_change: warning` for them.

### WebSocket {#websocket}

Monitor WebSocket endpoint availability.

**URL Format:**
```
ws://hostname/path
wss://hostname/path  # With TLS
```

| Option | Description | Example |
|--------|-------------|---------|
| URL | WebSocket endpoint | `wss://api.example.com/ws` |
| Timeout | Connection timeout | `10s` |

**Redirects:** a redirected handshake is followed for up to 10 hops; a loop
fails the check instead of running to the timeout. A hop to another origin
(another host or port, or a `wss` → `ws` downgrade) carries none of the
configured headers, nor `Authorization`, `Proxy-Authorization`, `Cookie` or
`Referer`. The names (never the values) of the headers withheld are listed in
the `redirect_dropped_secret_headers` output.

### RDP (Remote Desktop) {#rdp-remote-desktop}

Monitor Remote Desktop Protocol servers. Unlike a plain TCP/3389 port probe, this checker performs the **pre-auth RDP negotiation handshake** (X.224 Connection Request/Confirm, MS-RDPBCGR): a valid answer proves the RDP listener (TermService, xrdp, …) actually parsed the request — not just that a firewall forwards the port. The handshake needs **no credentials** and stops before any authentication.

With **username and password** set, the check goes further: it completes a **real interactive Windows logon** — CredSSP/NLA, the full connection sequence, a settle wait until the screen stops painting, an optional screenshot, and an explicit session end (log off by default, or disconnect). See the caveats below; this mode is a user-visible logon, not a probe.

| Option | Description | Default |
|--------|-------------|---------|
| Host | RDP server hostname or IP | - (required) |
| Port | TCP port | `3389` |
| Timeout | Check timeout (max `30s` pre-auth, `90s` with credentials) | `5s` pre-auth, `45s` with credentials |
| Require NLA | Mark **down** unless the server selects Network Level Authentication (CredSSP) — catches NLA silently disabled by policy | off |
| Cert warning (days) | Mark **warning** when the server certificate expires in at most this many days. `0` = off | off |
| Cert critical (days) | Mark **down** when the server certificate expires in at most this many days. Must be ≤ Cert warning. `0` = off | off |
| Username / Password | Perform an authenticated interactive logon. Both must be set together | off |
| Domain | Windows domain for the logon (optional; local accounts leave it empty) | off |
| Screenshot | Capture a PNG of the desktop once the logon settles (authenticated runs only) | off |
| End session | `logoff` (default) or `disconnect` | `logoff` |

- **Default verdict** = TCP connect + a valid X.224 Connection Confirm. A negotiation failure (`RDP_NEG_FAILURE`, e.g. `HYBRID_REQUIRED_BY_SERVER`) or a non-RDP answer yields **down**.
- The negotiated **security protocol** (`rdp`, `tls`, `nla`, `nla_ex`, `rdstls`) and the server's negotiation flags are reported in the check output.
- When a TLS-based protocol is selected, the checker completes one TLS handshake to read the **server certificate** (subject, issuer, expiry, self-signed flag). RDP certificates are routinely self-signed or from an internal CA, so only the leaf's expiry is inspected — the chain is deliberately not validated. An already-expired certificate is always **down**.
- **Authenticated failure states** carry distinct codes in the check output: `auth_rejected` (bad password, locked account, or a domain that disabled NTLM), `logon_timed_out` (the desktop never settled within the timeout), and `session_disconnected` (the server ended the session — licensing, policy, or "another user is logged on").
- A failed **log off** or screenshot after a successful logon is reported in the output details but never turns an `up` run down: the logon itself succeeded.
- The check runs at most **4 RDP logons at a time** per worker; a saturated worker reports a timeout on the late check rather than queueing invisibly.

#### Authenticated runs are real Windows logons {#authenticated-runs-are-real-windows-logons}

:::warning
Every authenticated run is a **real interactive Windows logon**:

- it loads a user profile and runs logon scripts / GPOs;
- it may consume an RDS client access license;
- on a single-session server (or with "restrict to one session per user") it can **disconnect a real logged-in user**;
- it shows up in the Security event log (4624/4634) every run.

So: use a dedicated monitoring account, never a person's account, and keep the interval long — the **minimum period is 15 minutes** for every authenticated run, enforced by the API.
Authentication is NTLM through CredSSP only; Kerberos is not supported, so domains that disable NTLM will fail at NLA with a clear error.
:::

:::note Network access
RDP hosts are typically reachable only from inside a network — run the check from a worker with network access to the host. The handshake is pre-auth and closes cleanly, so it generates connection events but no authentication-failure noise in Windows event logs.
:::

### VNC {#vnc}

Monitor VNC servers (the RFB protocol, RFC 6143). Unlike a plain TCP/5900 port probe, this checker reads the server's `RFB xxx.yyy` banner, negotiates a protocol version (3.3, 3.7 or 3.8) and reads the list of **authentication methods** the server offers. A server offering **no authentication** (security type 1, "None") is marked **down** by default: an exposed VNC desktop anyone can attach to is almost always a mistake.

With a **password** set, the check also logs in with the strongest method both sides support (see [Authentication methods](#vnc-authentication-methods)), reads the desktop size and name, and can capture a **screenshot** of the desktop. The connection always sets the *shared* flag, so the check never disconnects a viewer already attached to the desktop.

| Option | Description | Default |
|--------|-------------|---------|
| Host | VNC server hostname or IP | - (required) |
| Port | TCP port (display `:0` is `5900`, `:1` is `5901`, ...) | `5900` |
| Timeout | Check timeout (max `60s`) | `10s` |
| Username | Used by VeNCrypt Plain and Apple Remote Desktop (at most 63 bytes). Needs a password | off |
| Password | Password. VNC authentication only uses the first 8 characters; VeNCrypt Plain and Apple Remote Desktop use it whole. Stored encrypted | off |
| Verify TLS certificate (`tlsVerify`) | VeNCrypt only: verify the certificate chain and hostname. Off because VeNCrypt certificates are almost always self-signed. The certificate is reported either way | off |
| `warningDays` / `criticalDays` | VeNCrypt certificate expiry thresholds (API only): **warning** / **down** when it expires within that many days. An expired certificate is always down | off |
| Require authentication | Mark **down** when the server offers security type None | on |
| Screenshot | Capture a PNG of the desktop after logging in (needs a password) | off |

- **Without a password** the verdict is the handshake: TCP connect, a valid RFB banner and a non-empty list of security types. Nothing is authenticated.
- The check output lists `rfbVersion` (negotiated), `serverRfbVersion` (announced), `securityTypes` (name and number of each offered method) and, after a login, `desktopName`, `width` and `height`. Timings: `connect_ms`, `handshake_ms`, `auth_ms`, `first_frame_ms`.
- After a login the output also has `securityType` (the method used) and, for VeNCrypt, `vencryptSubtype` plus the certificate: `certSubject`, `certIssuer`, `certExpiresAt`, `certSelfSigned` and the `days_remaining` metric.
- **Failures** carry a stable `failure_code` in the output: `CONNECTION_FAILED`, `NOT_RFB` (the port answers another protocol), `SERVER_REFUSED` (the server sent an empty method list and a reason), `NO_AUTH_OFFERED` (None offered while authentication is required), `AUTH_TYPE_UNSUPPORTED` (a password is set but no offered method is usable, for example only RealVNC RA2, Apple Remote Desktop without a username, or VeNCrypt with only anonymous-TLS sub-types; the offered list is in the message), `TLS_FAILED` (the VeNCrypt TLS handshake failed, or the certificate did not verify with `tlsVerify` on), `CERT_EXPIRY` (the VeNCrypt certificate is expired or inside a threshold), `AUTH_FAILED` (wrong password, with the server's reason), `TOO_MANY_ATTEMPTS` (the server's brute-force lockout), `NO_FRAME` (a configured screenshot never arrived) and `PROTOCOL_ERROR`.
- There is no special minimum period: attaching to a VNC console has no logon side effects.

#### Authentication methods {#vnc-authentication-methods}

The check picks the first method in this order that the server offers and the configured credentials can satisfy:

| Method | RFB type | Needs | Typical servers | Supported |
|--------|----------|-------|-----------------|-----------|
| VeNCrypt `X509Plain` | 19 / 262 | username + password | TigerVNC, libvirt/QEMU with a certificate | yes |
| VeNCrypt `X509Vnc` | 19 / 261 | password | TigerVNC, libvirt/QEMU | yes |
| VeNCrypt `X509None` | 19 / 260 | password set, **Require authentication** off | libvirt/QEMU | yes |
| Apple Remote Desktop | 30 | username + password | macOS Screen Sharing | yes |
| VNC Authentication | 2 | password | almost every server | yes |
| None | 1 | **Require authentication** off | | yes |
| VeNCrypt `TLSNone` / `TLSVnc` / `TLSPlain` | 19 / 257-259 | | TigerVNC without a certificate | no: anonymous Diffie-Hellman TLS, which Go does not implement |
| RealVNC RA2 / RA2ne | 5 / 6 | | RealVNC Server | no: proprietary |

If VeNCrypt is offered but none of its sub-types is usable (for example `X509Plain` without a username, or only `TLS*`), the check reconnects and uses the next method the server offers, such as VNC authentication. Many servers do lock out after repeated wrong passwords, so fix a failing password quickly.

:::note Network access
VNC hosts are typically reachable only from inside a network. Run the check from a worker with network access to the host, or through a [tunnel](./tunnels.md).
:::

### Website crawl {#website-crawl}

Crawl a whole website for **broken links**, **mixed content** and **sitemap errors**. A crawl is a long job (hundreds of pages), so it runs as a series of short slices: each slice fetches up to 20 URLs in about 10 seconds, saves its progress and gives its runner back. A crawl never blocks your other checks, and a worker restart resumes it from the last saved slice.

| Option | Description | Default |
|--------|-------------|---------|
| URL | Start page. Its host is the crawled site (`www` and the apex are different hosts) | - (required) |
| Max pages (`maxPages`) | Internal URLs fetched per run, between 1 and 2000 | `200` |
| Check external links (`checkExternalLinks`) | `HEAD` every external link once per run (`GET` when the server refuses `HEAD`) | on |
| Check mixed content (`checkMixedContent`) | Report `http://` resources on `https` pages | on |
| Sitemap (`sitemap`) | `auto` reads the `Sitemap:` lines of `robots.txt`, else `/sitemap.xml`. `off`, or a sitemap URL | `auto` |
| Respect robots.txt (`respectRobots`) | Skip the paths `robots.txt` disallows. Turn it off to crawl a staging site that disallows everything | on |
| `include` / `exclude` | Up to 20 path prefixes or globs each (`/blog`, `/*/print`). An include that starts with a host (`www.acme.com`) adds that host to the crawled site | none |
| `concurrency` | Parallel requests, 1 to 4 | `2` |
| `delayMs` | Pause between requests, 0 to 5000 ms | `250` |
| Timeout (`timeout`) | Per request, 1 to 30 s | `10s` |
| `maxRunDuration` | A run still going after this ends with what it found, marked incomplete. 5 min to 2 h | `30m` |
| `failOn` | Finding types that make the run **down** | `broken_link`, `mixed_content_active`, `sitemap_error` |

Findings:

| Type | Meaning | Default effect |
|------|---------|----------------|
| `broken_link` | Internal link answering 4xx/5xx, a network error, or a redirect loop | down |
| `broken_external_link` | External link answering 4xx/5xx or a network error | warning |
| `mixed_content_active` | `http://` script, stylesheet, iframe, object or form action on an `https` page | down |
| `mixed_content_passive` | `http://` image, audio, video or source on an `https` page | warning |
| `sitemap_error` | Sitemap unreachable or invalid XML, or a listed URL not answering 2xx | down |

- The result output carries the count per type, the first 50 findings, `newFindings` (findings absent from the previous run) and `pagesCrawled`. Incident notifications name the new findings first.
- The full findings list of the last 5 runs is downloadable from the check page (or `GET /api/v1/orgs/{org}/checks/{check}/crawl-reports`). `GET .../checks/{check}/run` shows the run in progress and `DELETE` on it cancels it.
- Each fetched URL counts as one execution against your organization's checks-per-minute limit: a daily 500-page crawl counts as 500 executions per day.
- A crawl runs from one region only. It can be a [private location](./private-locations.md#crawl-from-a-private-location): the location's agents crawl an intranet or a staging site the cloud cannot reach. Its minimum period is `1h`, default `24h`.
- The crawler identifies itself as `SolidPing-Crawler/<version> (+https://solidping.io/bot)` and only parses server-rendered HTML (no JavaScript).

### Application health {#application-health}

Read the health endpoint your application already exposes and get one result **per component** ("Redis is down", not "assertion failed"). The check sends the same request as an HTTP check, parses the JSON body with one of the formats below and turns it into a list of components. One check, one incident: the components live in the result output.

| Format (`format`) | Produced by | Component statuses |
|---|---|---|
| `spatie` | `spatie/laravel-health`: a `checkResults` array | `ok`, `warning`, `failed`/`crashed` (down), `skipped` |
| `spring` | Spring Boot Actuator `/actuator/health`: `status` plus `components` (or legacy `details`). Nested components are named `parent.child` | `UP`, `DOWN`/`OUT_OF_SERVICE` (down), `UNKNOWN` |
| `ietf` | IETF `draft-inadarei-api-health-check` (`application/health+json`): a `checks` object. Several entries under one key are named `key#componentId` | `pass`, `warn`, `fail` (down) |
| `aspnet` | ASP.NET Core HealthChecks (UI response writer): an `entries` object | `Healthy`, `Degraded`, `Unhealthy` (down) |
| `microprofile` | MicroProfile Health (Quarkus, Open Liberty): a `checks` array of `{name, status}` | `UP`, `DOWN` (down) |
| `simple` | Anything else with a top-level `status` string and no components | `ok`/`up`/`pass`/`healthy`, `warn`/`degraded`, everything else is down |

`auto` (the default) tries them in this order and uses the first whose JSON shape matches. The URL is never used for detection.

| Option | Description | Default |
|--------|-------------|---------|
| URL, method, headers, `secretHeaders`, basic auth, TLS, redirects, `ipVersion`, SSH tunnel | Exactly the [HTTP check](#httphttps) request options | - |
| `format` | One of the formats above, or `auto` | `auto` |
| `maxAge` | Results whose timestamp (spatie `finishedAt`, ietf `time`) is older than this are stale and the check is down. `0` disables. Ignored by formats without a timestamp | `10m` |
| `ignore` | Up to 50 component names left out of the verdict (exact match) | none |
| `components` | Per-component downgrade: `{"Cache": {"onFailed": "warning"}}`. `onFailed` is `down` or `warning` | none |

The HTTP body and status assertions (`body_expect`, `body_pattern`, `json_path_assertions`, `bodyAssertions`, `expected_status`, `expected_status_codes`) are refused on a health check: the health document is the only thing that judges the response.

Health endpoints answer `503` with a JSON body when unhealthy (Spring, ASP.NET), so any HTTP status with a parseable body is judged by the body. A `503` with an HTML body is down.

The verdict, first match wins:

1. Network error or timeout: as an HTTP check.
2. Body not JSON, no format matches, or the forced `format` does not fit: **down**, `health response not recognised`.
3. Results older than `maxAge`: **down**, `health results are stale (last run 23 min ago)`. This catches the scheduled job that computes the results having stopped.
4. A non-ignored component failed (and its `onFailed` is `down`): **down**.
5. A non-ignored component is in warning, or failed with `onFailed: warning`: **warning** (counts as up, opens no incident).
6. No components (`simple`): the status the application reports.
7. Otherwise **up**. `skipped` and `unknown` components are shown and never change the status.

The output has `format`, `finished_at`, the `components` (at most 100, `components_truncated` past that), and the `failed` and `warning` name lists. `error` lists the failing components as `Name: message`, joined with `; `, so notifications name them with no template change. Metrics: `components_total`, `components_failed`, `components_warning`, plus numeric component metadata as `meta.<component>.<key>` (at most 20 per check).

### Vendor status page {#vendor-status}

Get alerted when a vendor you depend on (GitHub, Cloudflare, OpenAI...) declares an outage on its own status page, usually before your own checks notice. The check reads fourteen page formats: the Atlassian Statuspage v2 summary (`<url>/api/v2/summary.json`, which incident.io status pages also serve) and the pages hosted by Uptime.com (the JSON endpoint `<url>/statuspage/<slug>/ajax`, the one the page's own front-end polls, not a documented API), Instatus (`<url>/v2/components.json`, plus `<url>/summary.json` for the incident name when something is not up) Better Stack (`<url>/index.json`), Status.io (`api.status.io/1.0/status/<page id>`, the id found in the page HTML), UptimeRobot (`<url>/api/getMonitorList/<key>`, the key found in the page HTML) and Statuspal (`statuspal.eu` or `statuspal.io` `/api/v2/status_pages/<subdomain>/summary`, the subdomain taken from the page host or its HTML). The Status.io and Statuspal API hosts are fixed, never read from the page. Self-hosted pages are read too: Gatus (`<url>/api/v1/endpoints/statuses`, each endpoint a component, its id the `key`, the last result deciding), Cachet (`<url>/api/v1/components`, all pages, disabled components skipped, plus `<url>/api/v1/incidents` when something is not up) and Uptime Kuma (`<url>/api/status-page/<slug>` for the names and `<url>/api/status-page/heartbeat/<slug>` for the states; `<slug>` comes from a `/status/<slug>` URL, `default` otherwise). Two bespoke pages are known by their host and never probed: Google Cloud (`status.cloud.google.com`, `<url>/incidents.json`; the components lookup lists `<url>/products.json`) and AWS (`health.aws.amazon.com`, or `status.aws.amazon.com` which redirects there, `/public/currentevents`, a UTF-16 JSON document that is decoded first). They list open problems, not components: a product, service or region that no open event mentions is up, and a watched id is never reported missing. Slack is known by its host too (`slack-status.com`, or `status.slack.com`): `<url>/api/v2.0.0/current` lists the active incidents, each naming the services it affects (`Messaging`, `Login/SSO`...); a watched service is judged from the active incidents that list it, and one that none lists is up. Last, a plain RSS 2.0 or Atom feed (Azure publishes nothing else) is read as a best-effort fallback: its `url` is the feed URL itself and it has no components. Hund pages are not supported (no public JSON document), nor are pages built on other products.

Pick the vendor from the catalog (about 40 providers) or enter a custom `https` URL, then optionally select the components you care about. With no component selected the whole page is judged.

| Scope | Page / component status | Result |
|---|---|---|
| Whole page | `none`, `maintenance` | up |
| Whole page | `minor` | warning |
| Whole page | `major`, `critical` | down |
| Selected components | `operational`, `under_maintenance` (`notification` on Uptime.com, `OPERATIONAL` / `UNDERMAINTENANCE` on Instatus, `operational` / `maintenance` on Better Stack) | up |
| Selected components | `degraded_performance` | warning |
| Selected components | `partial_outage`, `major_outage` | down |

On Status.io, codes 100 (operational) and 200 (planned maintenance) are up, 300 is warning, 400, 500 and 600 (security event) are down; a component with locations is as bad as its worst one. On UptimeRobot, a monitor is up (a paused one too), warning (`warning`) or down (`danger`). On Statuspal, no incident and `scheduled` are up, `minor` is warning and `major` is down. On Instatus, `DEGRADEDPERFORMANCE` is warning and `PARTIALOUTAGE` / `MAJOROUTAGE` are down. On Better Stack, `degraded` is warning and `downtime` is down. On Google Cloud, an open incident (one with no `end`) is down for `SERVICE_OUTAGE`, warning for `SERVICE_DISRUPTION` and up for `SERVICE_INFORMATION` (`status_impact`, the field the public page draws its icons from). On AWS, an event `status` of `1` (informational) is up, `2` (degradation) warning and `3` (disruption) down. On Gatus, a successful last result is up and a failed one is down; an endpoint with no result is an error. On Cachet, 1 is up, 2 is warning, 3 and 4 are down. On Uptime Kuma, 1 (up) and 3 (maintenance) are up, 2 (pending) is warning, 0 is down, and a monitor with no heartbeat is an error. On Slack, an active incident of type `outage` is down, `incident` is warning and `notice` is up; a `resolved` one is ignored. On a feed, an entry newer than 24 hours whose title and text hold none of `resolved`, `completed`, `mitigated`, `restored` or `closed` is a warning, never down. An unknown value is an error, never down.

With several components selected the worst status wins. On an Uptime.com, Instatus, Better Stack, Status.io, UptimeRobot, Statuspal, Gatus, Cachet or Uptime Kuma page the whole page is the worst component (group headers are left out), never its `global_is_operational` flag, which is false during maintenance too.

| Option | Description | Default |
|--------|-------------|---------|
| `url` | Root of the vendor status page, `https` only. A trailing `/api/v2/summary.json` or `/statuspage/<slug>` is removed | required |
| `components` | Up to 100 component ids to judge instead of the whole page. Google Cloud: a product id from the picker, optionally `<productId>@<location>` (`...@europe-west1`; an incident counts if it lists that location or `global`). AWS: a service key `<service>-<region>` (`ec2-us-east-1`) or a bare region (`us-east-1`) for every service of that region; type it, there is no public catalog | whole page |
| `provider` | Catalog slug, used for the default name. It does not select the page format (that is `format`); an unknown slug is rejected, so leave it out for a page that is not in the catalog | none |
| `format` | `statuspage`, `uptime-com`, `instatus`, `better-stack`, `status-io`, `uptimerobot`, `statuspal`, `gatus`, `cachet`, `uptime-kuma`, `google-cloud`, `aws`, `slack` or `feed`. Empty detects it on the first run and stores it | detected |
| `pageSlug` | Page identifier of Uptime.com (slug, kept when the URL ends in `/statuspage/<slug>`), Status.io (24 hex page id), UptimeRobot (page key) or Statuspal (`<subdomain>@eu` or `<subdomain>@io`) or Uptime Kuma (slug, kept when the URL ends in `/status/<slug>`); otherwise detected from the page | detected |

- The default period is `5m`.
- The `feed` format is a best-effort fallback. A feed has no components and no machine status, only dated entries: it cannot tell an outage from a notice (an open entry is only ever a warning; set the check's escalation on warning to be paged), it forgets an entry after 24 hours, it reads at most 50 entries, and it only knows an entry is over if the text says so. Set `format: feed` explicitly when the feed URL contains `/status/` or `/api/v2`; the auto-detection reads the URL normalized like any page URL.
- Format detection: with no `format`, a Google Cloud, AWS or Slack host is recognised by its name (no probing). Otherwise the first run tries the Statuspage summary, then looks for `/statuspage/<slug>` in the page's HTML and reads the Uptime.com endpoint, after trying the Instatus and Better Stack documents, then the Status.io, UptimeRobot and Statuspal identifiers in the same HTML (fetched once), then the Gatus, Cachet and Uptime Kuma documents (one request each) and, last, an RSS/Atom feed at the URL itself. The result is stored in the check config (`format`, `pageSlug`), so the next runs make one request. A page that is neither is an error: "not a supported status page (Statuspage v2, Uptime.com, Instatus, Better Stack, Status.io, UptimeRobot, Statuspal, Gatus, Cachet, Uptime Kuma, Google Cloud, AWS, Slack or an RSS/Atom feed)". The form shows it under the URL as soon as you enter the page; creating the check through the API stays possible, and the first run reports the same message.
- If a page changes product, the saved `format` no longer matches and the check errors with a message asking you to clear `format`; clear it (or pick the vendor again in the form) to detect it again. There is no silent re-detection.
- Unreachable is an error, never down: if the status page cannot be fetched, answers something other than HTTP 200, does not return a v2 summary, or a selected component no longer exists (the error names its id), the result is an error. A vendor whose status page is down says nothing about the vendor, and it never opens an incident.
- The output `error` line names the active incident: `GitHub: "Incident with Actions" (major) https://stspg.io/xxxx`. The output also carries `components` (`id`, `name`, `status` of every component of the page) and `incidents` (`name`, `impact`, `status`, `shortlink`, `updatedAt`), shown on the check page. The `error` line is set for Warning results too, not only Down.
- The fetch goes through the same egress guard, tunnels and timeouts as an HTTP check.
- Region placement: the check can run from any region, and results do not depend on where it runs. Pick one region to avoid several identical requests per period.

## Security & Certificates

### SSL/TLS Certificate {#ssltls-certificate}

Monitor SSL/TLS certificate expiration and validity.

| Option | Description | Example |
|--------|-------------|---------|
| Host | Target hostname | `example.com` |
| Port | HTTPS port | `443` |
| Warning Days | Days before expiry to warn | `30` |
| Critical Days | Days before expiry to alert | `7` |
| Require post-quantum key exchange (`requirePostQuantum`) | Turn the check to **Warning** when the server does not negotiate a post-quantum key exchange | `true` |
| Require post-quantum certificates (`requirePostQuantumCertificate`) | Turn the check to **Warning** when a certificate of the chain is not signed with a post-quantum algorithm (ML-DSA) | `false` |

**What gets checked:**
- Certificate validity
- Expiration date
- Chain validation
- Hostname verification
- Key exchange: every result reports the negotiated group (`keyExchange`, e.g. `X25519MLKEM768`) and whether it is post-quantum (`postQuantum`)
- Signatures: each certificate of the chain reports its signature algorithm and key type

**Post-quantum key exchange.** A hybrid key exchange such as `X25519MLKEM768`
protects today's traffic against "harvest now, decrypt later" attacks. With
`requirePostQuantum` on, a server that only negotiates a classical group
(`X25519`, `CurveP256`, ...) turns the check to **Warning**: amber, no incident,
no notification, because the endpoint still works and is still encrypted. An
expiring or invalid certificate still turns it **Down** as usual. The option is
off by default. In the dashboard, new SSL checks created from 1 February 2027
start with it ticked; existing checks are never changed.

**Post-quantum certificates.** The key exchange protects the traffic; the
certificate signature proves the server's identity. No public certificate
authority issues post-quantum (ML-DSA) certificates yet, and browsers do not
accept them, so `requirePostQuantumCertificate` turns every public site to
**Warning** today. It is useful for a private PKI that already issues ML-DSA
certificates, or once public CAs start. It is off by default and never ticked
on new checks. Every result reports `postQuantumCertificate` either way.

### Domain Expiration {#domain-expiration}

Monitor domain name registration expiration. Lookups go through RDAP
(RFC 7480–7484), the structured, HTTPS-based successor to WHOIS, with an
automatic fallback to WHOIS when RDAP can't answer (no RDAP service for the
TLD, a request error, or a response with no expiration date).

A few ccTLDs (`.io`, `.sh`, `.ac`) have an RDAP service that the IANA
bootstrap registry does not list: SolidPing knows their RDAP server and uses it
rather than WHOIS. When WHOIS is needed, the WHOIS server of each TLD is looked
up once a day, not on every run.

A lookup that fails on a network error (connection reset or refused, an HTTP
429 or 5xx) is retried once after 2 seconds. If it fails again, the check
reports **error** rather than **down**: the registry could not be reached,
which says nothing about the domain. A domain the registry does not know stays
**down**.

| Option | Description | Example |
|--------|-------------|---------|
| Domain | Domain name to check | `example.com` |
| Warning Days | Days before expiry to warn | `30` |
| Critical Days | Days before expiry to alert | `7` |
| Lookup method (Advanced) | `auto` (default, RDAP first with WHOIS fallback), `rdap` (RDAP only, no fallback), or `whois` (WHOIS only) | `auto` |
| Expiry date at the registrar (`paidUntil`) | Date the next renewal is paid up to, `YYYY-MM-DD` (see below) | `2027-12-27` |

The check result reports which path answered via a `method` field
(`"rdap"` or `"whois"`) alongside the existing `expiry_date`, `days_remaining`,
and `registrar` fields.

Expiry is graduated across two tiers, exactly like the SSL/TLS check: at or
below **Critical Days** the check goes **down** (pages); between Critical and
**Warning Days** it reports **warning** (amber, counts as up, no incident).
Existing checks that only set the legacy single threshold keep working
unchanged — it's treated as Critical Days, with Warning Days defaulting to
the same value.

#### Renewal already paid {#domain-paid-until}

*Since v0.73.*

A registrar often takes the payment for the next renewal weeks ahead, and
shows the new expiry date in its console right away, but only renews at the
registry a few days before expiry, or on the expiry date itself. Until then,
RDAP and WHOIS still give the old date, and the check warns, then alerts, for
a renewal that is already paid.

Set **Expiry date at the registrar** to the date the registrar shows. While
the registry expiry date is still ahead and earlier than this date, Warning
Days and Critical Days count down to this date instead. The check ignores the
field:

- once the registry publishes a date at or after it (the renewal is done:
  update the field the next year, or clear it);
- once the registry expiry date has passed: the domain did expire, whatever
  was paid, so the check goes **down**.

The result then carries `paid_until`, and `paid_days_remaining` when the field
drives the thresholds.

### DNSBL (DNS Blocklist) {#dnsbl-dns-blocklist}

Check whether an IP address or hostname is listed on DNS-based blocklists (DNSBLs) such as Spamhaus, SpamCop, Barracuda, or UCEPROTECT. This is essential for monitoring the reputation of mail servers and public IPs.

| Option | Description | Default |
|--------|-------------|---------|
| Target | IPv4 address or hostname to check | - (required) |
| Blocklists | List of DNSBL zones to query | `zen.spamhaus.org`, `bl.spamcop.net`, `b.barracudacentral.org`, `dnsbl-1.uceprotect.net` |
| Nameserver | Custom DNS resolver (`host` or `host:port`, port 53 by default) | system resolver |
| Timeout | Query timeout (max `60s`) | `10s` |

Hostnames are resolved to IPv4 before lookup. The result status follows this table:

| Outcome | Status |
|---|---|
| Listed on at least one blocklist | **Down** |
| Not listed, but at least one blocklist refused to answer with a `127.255.255.x` code | **Warning** (shown as **Degraded**, counts as up, opens no incident) |
| Clean on at least one blocklist, the others clean or timed out | **Up** |
| Every blocklist timed out or failed (SERVFAIL) without a refusal code | **Timeout** |

**Error/status codes.** DNSBLs reserve the `127.255.255.0/24` range for error and status replies rather than real listings — Spamhaus, for example, returns `127.255.255.254` when a query arrives via a public/open resolver (refused) and `127.255.255.255` when a rate limit is exceeded. SolidPing treats any `127.255.255.x` answer as an error code, **not** a listing: the affected zone is reported as inconclusive and the raw code is surfaced under `error_codes` in the check output. The check turns **degraded** (Warning) rather than down, because a refusal means *we could not check*, not *the target is listed*, and the output `message` names the zone, the code, its meaning and the fix, e.g. `zen.spamhaus.org returned 127.255.255.254: query via a public resolver refused, use a private resolver (nameserver option) or a Spamhaus DQS key`.

**Spamhaus from cloud IPs.** Because workers run on public cloud (and use the provider's shared resolvers), the public `zen.spamhaus.org` zone will typically be **refused** with `127.255.255.254`, which leaves the check degraded. To fix it and get reliable Spamhaus results, use the Spamhaus [Data Query Service (DQS)](https://www.spamhaus.com/product/data-query-service/): configure the DQS account-key blocklist zones and a dedicated resolver via the **Blocklists** and **Nameserver** options rather than querying the public `zen.spamhaus.org` zone.

## Database Checks

### PostgreSQL {#postgresql}

Monitor PostgreSQL database connectivity and query execution.

**URL Format:**
```
postgres://user:password@hostname:5432/database
```

| Option | Description | Example |
|--------|-------------|---------|
| URL | Connection string | `postgres://user:pass@db:5432/mydb` |
| Query | Optional test query | `SELECT 1` |
| Timeout | Connection timeout | `10s` |

### MySQL / MariaDB {#mysql--mariadb}

Monitor MySQL or MariaDB database connectivity and query execution.

**URL Format:**
```
mysql://user:password@hostname:3306/database
```

| Option | Description | Example |
|--------|-------------|---------|
| URL | Connection string | `mysql://user:pass@db:3306/mydb` |
| Query | Optional test query | `SELECT 1` |
| Timeout | Connection timeout | `10s` |

The username, password and database name must not contain any of `@ / ( ) ? & :` (a `${env:NAME}` or `${param:KEY}` reference is fine). Use a dedicated monitoring account whose password avoids them. The check never lets the server read local files (`LOAD DATA LOCAL INFILE` is always off).

### MongoDB {#mongodb}

Monitor MongoDB connectivity using the ping command.

**URL Format:**
```
mongodb://user:password@hostname:27017/database
```

| Option | Description | Example |
|--------|-------------|---------|
| URL | Connection string | `mongodb://user:pass@db:27017/mydb` |
| Timeout | Connection timeout | `10s` |

Usernames and passwords may contain any character, `@`, `:`, `/` and `?` included:
SolidPing passes them to the driver as they are, never inside a connection string.
Credentials authenticate against the `admin` database with SCRAM. The host must be
a hostname or an IP address.

### Redis {#redis}

Monitor Redis server availability using the PING command.

**URL Format:**
```
redis://hostname:6379
redis://:password@hostname:6379
```

| Option | Description | Example |
|--------|-------------|---------|
| URL | Connection string | `redis://redis:6379` |
| Timeout | Connection timeout | `10s` |

### Microsoft SQL Server {#microsoft-sql-server}

Monitor MSSQL database connectivity and query execution.

**URL Format:**
```
sqlserver://user:password@hostname:1433?database=mydb
```

| Option | Description | Example |
|--------|-------------|---------|
| URL | Connection string | `sqlserver://sa:pass@db:1433?database=mydb` |
| Query | Optional test query | `SELECT 1` |
| Timeout | Connection timeout | `10s` |

### Oracle Database {#oracle-database}

Monitor Oracle database connectivity and query execution.

**URL Format:**
```
oracle://user:password@hostname:1521/service
```

| Option | Description | Example |
|--------|-------------|---------|
| URL | Connection string | `oracle://user:pass@db:1521/orcl` |
| Query | Optional test query | `SELECT 1 FROM DUAL` |
| Timeout | Connection timeout | `10s` |

### ClickHouse {#clickhouse}

Monitor ClickHouse connectivity and query execution over the **native (binary)
protocol** — not the HTTP interface — so the check exercises the same transport
your analytics clients use.

| Option | Description | Example |
|--------|-------------|---------|
| Host | Server hostname | `clickhouse.example.com` |
| Port | Native port. Defaults to `9000`, or `9440` when TLS is on | `9000` |
| Username | Optional, defaults to ClickHouse's `default` user | `monitor` |
| Password | Optional password | |
| Database | Optional, defaults to `default` | `metrics` |
| Use TLS | Native protocol over TLS (required by ClickHouse Cloud) | `false` |
| Verify TLS certificate | Validate the server certificate. Requires TLS | `false` |
| Query | Optional test query, must start with `SELECT` | `SELECT 1` |
| Timeout | Connection timeout (max `30s`) | `10s` |

The check pings the server, then runs the query and reports its first cell. The
server version is reported in the result output, and `connection_time_ms` /
`query_time_ms` / `total_time_ms` are recorded as metrics.

## Email Services

### SMTP {#smtp}

Monitor SMTP server availability with optional authentication.

**URL Format:**
```
smtp://hostname:25
smtp://hostname:587
smtps://hostname:465  # With SSL
```

| Option | Description | Example |
|--------|-------------|---------|
| Host | SMTP server | `smtp.example.com` |
| Port | SMTP port | `25`, `587`, `465` |
| STARTTLS | Enable STARTTLS | `true` / `false` |
| Auth | Test authentication | `user:password` |
| Timeout | Connection timeout | `10s` |

#### Send mode: a real probe email {#smtp-send-mode}

By default the SMTP check stops at the handshake (EHLO/STARTTLS/AUTH) — it
proves the server is reachable and, optionally, that credentials work, but not
that mail submitted to it actually gets **delivered**. **Send mode** closes
that gap: on every check execution, after the normal handshake, SolidPing
submits a real, system-generated email through the monitored server and
addresses it to a paired [Email Reception check](#email-reception-passive-inbox)'s
tokenized address.

| Option | Description |
|--------|-------------|
| Send a probe email | Enables send mode |
| Mail From | Envelope sender for the probe email — the monitored server's outbound policy (SPF/DKIM alignment, relay ACLs) usually dictates it |
| Delivery check | Pick a paired [Email Reception check](#email-reception-passive-inbox); the dashboard fills in the recipient address from it |

The message itself is entirely system-generated — there is no subject or body
field to fill in, by design: this keeps the feature from ever becoming a way
to send arbitrary mail through a monitored server. It carries two headers the
Email Reception check reads to attribute and time the delivery:

```
X-SolidPing-Check: <the sending SMTP check's UID>
X-SolidPing-Sent-At: <RFC3339 send time>
```

If an intermediate mail server strips these headers, the Email Reception
check still ticks up as normal — only the attribution is lost, and the latency
falls back to the mail's `Date` header (see
[maximum delivery delay](#email-max-delivery-delay)).

**The two checks split responsibility cleanly:**
- The **SMTP check**'s own result reflects **submission only** — a `250`
  after `DATA` is up (with `submission_ms` recorded), any rejection is down
  with the server's reply.
- The paired **Email Reception check** reflects **end-to-end delivery** —
  it goes down (via its normal passive-overdue logic) if probes stop
  arriving within its period.

Submission failures and delivery failures are different problems with
different fixes, so keeping them as two checks gives each its own incident
lifecycle.

**Sizing the paired check's period.** The Email Reception check's period *is*
the delivery deadline. Size it generously:

```
email check period ≥ SMTP check interval + worst acceptable delivery time
```

Greylisting in particular can legitimately delay a first-time sender by
several minutes — a paired check sized too tightly will flap on nothing but
normal greylisting behavior.

**A 60-second floor applies to send-mode SMTP checks** — every execution
sends a real email, so an unbounded fast interval could flood the paired
inbox.

Several SMTP checks *may* target the same Email Reception check — the
headers keep each arrival attributable to its sender — but pairing one SMTP
check to one dedicated Email Reception check is the recommended setup; a
shared target's up/down state otherwise conflates multiple senders. Create
the Email Reception check first, then select it from the SMTP check's
delivery picker — SolidPing does not offer to create one on your behalf, to
keep the two checks' lifecycles independent (delete/rename either one
without surprising the other).

:::note Requires a configured inbox
Send mode requires the instance to have an email inbox configured (the same
one Email Reception checks use to receive mail) — see [Email Reception](#email-reception-passive-inbox).
The recipient address must also be at that inbox's domain; SolidPing rejects
anything else.
:::

**Under the hood, the recipient address is stored on the check, not
resolved at send time.** Picking a delivery check in the dashboard just
fills in the address for you — the same probe works identically from any
worker, including a [private location / deported
agent](./private-locations.md), with no extra setup. One consequence worth
knowing: SolidPing does not verify that the delivery check you name belongs
to your organization once it's just an address — anyone who already knows
another check's tokenized address could in principle aim a probe at it too.
The receiving inbox domain restriction still holds absolutely (a recipient
outside the instance's own inbox is never possible), and the tokenized
address itself is exactly as unguessable as it always was.

### IMAP {#imap}

Monitor IMAP server availability and authentication.

**URL Format:**
```
imap://hostname:143
imaps://hostname:993  # With SSL
```

| Option | Description | Example |
|--------|-------------|---------|
| Host | IMAP server | `imap.example.com` |
| Port | IMAP port | `143`, `993` |
| TLS | Use implicit TLS | `true` / `false` |
| STARTTLS | Enable STARTTLS | `true` / `false` |
| Timeout | Connection timeout | `10s` |

:::tip Port 993 always means implicit TLS
When creating the check as a JSON config rather than a URL, set `"tls": true`
explicitly alongside `"port": 993` — SolidPing also derives implicit TLS
automatically from port 993 if `tls`/`starttls` are both left unset, but
spelling it out keeps a copy-pasted config unambiguous.
:::

### POP3 {#pop3}

Monitor POP3 server availability and authentication.

**URL Format:**
```
pop3://hostname:110
pop3s://hostname:995  # With SSL
```

| Option | Description | Example |
|--------|-------------|---------|
| Host | POP3 server | `pop3.example.com` |
| Port | POP3 port | `110`, `995` |
| TLS | Use implicit TLS | `true` / `false` |
| STARTTLS | Enable STARTTLS | `true` / `false` |
| Timeout | Connection timeout | `10s` |

:::tip Port 995 always means implicit TLS
When creating the check as a JSON config rather than a URL, set `"tls": true`
explicitly alongside `"port": 995` — SolidPing also derives implicit TLS
automatically from port 995 if `tls`/`starttls` are both left unset, but
spelling it out keeps a copy-pasted config unambiguous.
:::

### Email Reception (Passive Inbox) {#email-reception-passive-inbox}

Verify end-to-end email **delivery** rather than just server connectivity. SolidPing generates a unique address for the check; when a message arrives at that address, the check is marked up. This is ideal for monitoring a full sending pipeline (queue → relay → inbox).

| Option | Description | Default |
|--------|-------------|---------|
| Token | Secret part of the unique receiving address. Always generated by the server: a `token` sent on create, update or import is ignored, and a cloned check gets a new one | auto-generated |

The receiving domain is configured by your administrator. Point a periodic test email (or your application's "send a heartbeat" job) at the generated address, and SolidPing reports an incident if expected mail stops arriving.

The address looks like `<token>@<address domain>`. A message counts as **up** by default. To report another status, use plus-addressing (`<token>+down@…`, also `+error`, `+running`, `+up`), an `X-SolidPing-Status` header, or a `[DOWN]`-style tag at the start of the subject, in that order of priority.

#### How mail reaches SolidPing (JMAP) {#email-reception-jmap}

SolidPing does not run a mail server. It reads one shared mailbox over
[JMAP](https://jmap.io/) (RFC 8620 and RFC 8621), so any mail server or
provider that speaks JMAP can host it. Every address at the address domain must
be delivered to that mailbox (a catch-all or wildcard alias).

An administrator sets it up once per instance under **Server → Email Inbox**:

| Field | Description | Default |
|-------|-------------|---------|
| JMAP Session URL | The server's session resource, e.g. `https://jmap.example.com/.well-known/jmap` | — |
| Username / Password | HTTP Basic credentials; an app password or token works | — |
| Address Domain | Domain of the generated check addresses | — |
| Inbox Mailbox | Mailbox SolidPing reads | `Inbox` |
| Processed Mailbox | Where handled messages are moved; created if missing | `Processed` |
| Fallback poll interval | Seconds between syncs when push is unavailable or silent | `900` |
| Processed / Failed Retention | Days before handled / unmatched messages move to the Trash | `30` / `7` |

**Test Connection** checks the credentials and mailboxes, and
**Sync Now** forces a sync. When the server advertises a JMAP push
(EventSource) URL, SolidPing reacts to new mail within seconds and the status
shows **Live**. Otherwise it polls at the fallback interval and shows
**Polling**: set the email-reception check's period above that interval, or
lower the interval.

:::note Passive check
Email-reception checks are receive-only — SolidPing waits for mail instead of actively probing a server. Combine it with an [SMTP check](#smtp) to also monitor outbound connectivity, or use SMTP [send mode](#smtp-send-mode) to have SolidPing generate and submit that probe email for you automatically.
:::

#### Two kinds of result rows {#email-result-rows}

Exactly like the [Heartbeat check](#heartbeat-result-rows), an email-reception
check writes two kinds of row: the **signal** row recorded when a message
actually arrives, and the **scheduler evaluation** row SolidPing writes every
period. Evaluation rows carry `evaluation: true`, no region, and
`lastSignalAt` / `lastSignalResultUid` pointing at the last email received;
signal rows carry none of that. The messages read `Email on time`,
`Email overdue`, `Last email reported failure` and `No email received`,
following the same table. Branch on `evaluation`, not on the message text.

Like a heartbeat check, an email-reception check has no regions and follows
the same timing rules: 1× the period, and 2 periods of grace for a new check
that has not received its first email yet.

#### Maximum delivery delay {#email-max-delivery-delay}

Set `max_delivery_delay` (a duration such as `10m`, at least `1m` and lower than
the check period) to fail a mail that takes too long to arrive.

The send time of a mail comes from one of two sources, recorded in the result
as `sentAtSource`:

- `header`: the `X-SolidPing-Sent-At` header that a paired
  [SMTP check in send mode](#smtp-send-mode) puts on its probe. This is
  SolidPing's own clock and always wins when present.
- `date`: otherwise, the mail's `Date` header. Any sender (a cron report, an
  application's own probe) gets a latency this way, but it is the sender's
  clock: a skewed sender clock skews the latency.

A mail with neither, or whose send time is after its reception or more than
24 hours before it (a clock problem), gets no latency and is never judged late.

The result duration of an email check is the delivery latency (send to receive),
so the response-time chart and the slow rule see it. With a limit set:

- **Arrived late.** The result is `down` with `delivered after 13m29s, limit 10m`.
  An explicit `down` from the sender wins over the delay; when sender
  authentication also fails, both messages are joined.
- **Never arrived.** With a paired SMTP check, the check goes `down` at send
  time + limit, without waiting for its period, with
  `sent at 09:52, not received after 10m` (one row per missed probe). A check
  fed only by third-party mail has no send to wait for, so it keeps the
  period-based verdict. A probe that arrives afterwards is recorded as late. The check
  recovers on the next probe that arrives in time.

Advice: a 10 minute limit calls for an **hourly** SMTP probe, not a daily one.
The slow rule defaults to 3 slow probes out of 6, so for one mail a day set it
to 1 of 1.

## Remote Access

### SSH {#ssh}

Monitor SSH server availability.

**URL Format:**
```
ssh://hostname:22
```

| Option | Description | Example |
|--------|-------------|---------|
| Host | SSH server | `server.example.com` |
| Port | SSH port | `22` |
| Timeout | Connection timeout | `10s` |

An SSH check with `expected_fingerprint` and credentials can be used as a [tunnel](./tunnels.md) by other checks. It can itself be tunneled (`tunnelCheckUid`): the check then connects to its server through the referenced tunnel, which is how a [chain of tunnels](./tunnels.md#chained-tunnels) is built.

### SOCKS5 {#socks5}

Monitor a SOCKS5 proxy (RFC 1928). The check connects to the proxy, runs the greeting and, with a username, the username/password authentication (RFC 1929). With a **test target** it also asks the proxy to `CONNECT` to that `host:port`, which proves the proxy forwards and not only authenticates. A socks5 check is also a [tunnel](./tunnels.md): other checks can reach their target through the proxy.

| Option | Description | Default |
|--------|-------------|---------|
| Host | Proxy hostname or IP | - (required) |
| Port | Proxy port | `1080` |
| Username | Username for the RFC 1929 authentication. Empty: the check offers "no authentication" only | off |
| Password | Password (at most 255 bytes). Stored encrypted; `${env:NAME}` references work like everywhere else | off |
| Timeout | Whole probe timeout (max `60s`) | `10s` |
| Test target (`testTarget`) | `host:port` to `CONNECT` to through the proxy. The hostname is sent unresolved, the proxy resolves it | off |

- Metrics: `connection_time_ms` (TCP connect to the proxy), `handshake_time_ms` (greeting and authentication) and, with a test target, `connect_request_time_ms`.
- **Down** when the proxy cannot be reached, rejects the credentials, accepts none of the offered methods, or refuses the `CONNECT`. The output names the failing `step` (`connect`, `handshake`, `connect_request`) and, for a refused `CONNECT`, the SOCKS `reply_code` (for example `2`, connection not allowed by ruleset, or `5`, connection refused).
- The proxy is dialed through the worker's egress policy, like any other target, or through a tunnel when the socks5 check itself has a `tunnelCheckUid`.

### FTP {#ftp}

Monitor FTP server availability.

**URL Format:**
```
ftp://hostname:21
```

| Option | Description | Example |
|--------|-------------|---------|
| Host | FTP server | `ftp.example.com` |
| Port | FTP port | `21` |
| Timeout | Connection timeout | `10s` |

### SFTP {#sftp}

Monitor SFTP server availability.

**URL Format:**
```
sftp://hostname:22
```

| Option | Description | Example |
|--------|-------------|---------|
| Host | SFTP server | `sftp.example.com` |
| Port | SFTP port | `22` |
| Timeout | Connection timeout | `10s` |
| Host key fingerprint | Optional pin on the server's host key | `SHA256:uNiVztks…` |

**Pinning the host key.** Leave *Host key fingerprint* empty and the check
accepts whatever key the server presents — it is a reachability probe against a
host you own. Either way, the fingerprint the server actually presented is
written to the check's output as `host_key_fingerprint`, so you can read it off
a passing check and paste it back into the field. Once set, a server presenting
a different key fails the check with both fingerprints in the message, and the
rejection happens during the handshake rather than after it. The value uses the
same `SHA256:…` form as the SSH check, so `ssh-keyscan host | ssh-keygen -lf -`
produces it.

## Messaging & Streaming

### gRPC {#grpc}

Monitor gRPC services using the standard health check protocol (`grpc.health.v1`).

**URL Format:**
```
grpc://hostname:50051
```

| Option | Description | Example |
|--------|-------------|---------|
| Host | gRPC server | `api.example.com` |
| Port | gRPC port | `50051` |
| Service | Service name to check — leave empty for overall server health | `my.service.v1` |
| TLS | Encrypt the connection | `true` / `false` |
| Skip TLS verification | Accept an invalid, expired or self-signed certificate | `true` / `false` |
| Metadata | Request metadata sent on every health RPC, stored in plain text | `x-tenant: acme` |
| Secret metadata | Same, but stored encrypted — for bearers and API keys | `authorization: Bearer …` |
| Timeout | Overall check timeout (1–30s) | `10s` |

**Named service vs overall health.** With no service name the check asks for the
server's overall health, which every health server answers. With a service name
it asks about that one service — and if the server never registered it, the
check reports `service "…" is not registered with the health server` rather than
a raw `NotFound` RPC error. A service that answers `NOT_SERVING` is reported
**down but still timed**, so you can watch a service slow down before it drains.

**TLS modes.** `tls: false` speaks plaintext HTTP/2 (h2c). `tls: true` verifies
the server certificate normally. `tls: true` with `tlsSkipVerify: true` encrypts
the connection but accepts any certificate — useful for an internal service with
a self-signed certificate, but it means the check reports up even when the
certificate is invalid or expired.

**Request metadata.** Both maps are sent as gRPC request metadata on the health
RPC, which is what lets you check a health endpoint sitting behind an
authenticating proxy. `metadata` stays in the public, searchable configuration;
`secretMetadata` is encrypted at rest and never returned by the API. Keys must be
lowercase (gRPC lowercases them on the wire) and use only letters, digits, `-`,
`.` or `_`; the `grpc-` prefix is reserved by the gRPC runtime and `-bin` keys
(binary metadata) are not supported.

**Metrics.** The connection is established and timed phase by phase rather than
being absorbed by the first RPC:

| Metric | Meaning |
|--------|---------|
| `dns_time_ms` | Name resolution. Absent for a literal IP and for a tunneled check (which resolves on the far side of the bastion) |
| `connect_time_ms` | TCP connection |
| `tls_time_ms` | TLS handshake. Absent for a plaintext (h2c) check |
| `rpc_time_ms` | The health RPC itself |
| `total_time_ms` | End to end |

A failing check names the phase it died in (`dns`, `connect`, `tls-handshake` or
`rpc`), so a name that does not resolve, a refused port, a broken TLS handshake
and an unhealthy service are no longer the same error message.

:::note Deprecated
The `keyword` / `invertKeyword` options match a substring of the serving-status
enum (`SERVING` / `NOT_SERVING`), which the serving-status check already covers.
They still work for checks that set them, but they are not offered in the
dashboard and should not be used for new checks.
:::

### Kafka {#kafka}

Monitor Apache Kafka broker connectivity.

**URL Format:**
```
kafka://hostname:9092
```

| Option | Description | Example |
|--------|-------------|---------|
| Broker | Kafka broker address | `kafka:9092` |
| Timeout | Connection timeout | `10s` |

### RabbitMQ {#rabbitmq}

Monitor RabbitMQ, in one of two modes.

**AMQP mode** (the default) connects over the AMQP protocol itself and,
optionally, inspects a queue's depth and consumer count:

| Option | Description | Example |
|--------|-------------|---------|
| Host | RabbitMQ hostname | `rabbitmq.example.com` |
| Port | AMQP port | `5672` |
| Username / Password | AMQP credentials | `guest` / `guest` |
| Virtual Host | AMQP vhost | `/` |
| Queue | Queue to inspect (optional) | `my-queue` |
| TLS | Connect over `amqps://` | |
| Timeout | Connection timeout | `10s` |

**Management mode** talks to RabbitMQ's HTTP management API instead. It keeps
the same backward-compatible up/down probe (`GET /api/health/checks/alarms`
— down the moment RabbitMQ's own resource alarm is already active and
blocking publishers), and adds an early-warning layer on top: it also reads
each node's memory and disk figures from `GET /api/nodes` and can grade them
against two-tier warning/critical thresholds — so a check can page *before*
RabbitMQ's own watermark trips, not only once it already has.

| Option | Description | Example |
|--------|-------------|---------|
| Host | RabbitMQ hostname | `rabbitmq.example.com` |
| Management Port | Management API port | `15672` |
| Username / Password | Management API credentials | `guest` / `guest` |
| Memory used warning/critical | Ceiling on memory used: a percentage of RabbitMQ's high watermark, or a byte size | `80%`, `1.5GiB` |
| Disk free warning/critical | Floor on free disk: a byte size only | `10GiB` |
| Timeout | Connection timeout | `10s` |

Memory accepts a percentage because RabbitMQ reports both `mem_used` and the
high watermark (`mem_limit`) per node, so "80% of the watermark" is a
computable ratio. Disk accepts a byte size only: the management API reports
`disk_free` and the low watermark but never the volume's total size, so
there is no denominator to compute a percentage of.

In a cluster, the worst node decides the check's status: a critical breach on
any node fails the check, a warning breach (with no critical breach anywhere)
puts it in the amber warning state, which counts as up and never opens an
incident. Metrics are recorded on every management-mode execution, with or
without thresholds configured, so a check gains memory/disk history for free.

Thresholds are only accepted in management mode — AMQP has no visibility
into a node's resource usage.

The management API calls never follow a redirect: their URL is built from the
configured host and port, so a redirect is unexpected, and following it could
hand the Basic auth credentials to another host or resend them over plain
`http`. A redirect response fails the call with its status code.

### MQTT {#mqtt}

Monitor MQTT broker connectivity via subscription.

**URL Format:**
```
mqtt://hostname:1883
mqtts://hostname:8883  # With TLS
```

| Option | Description | Example |
|--------|-------------|---------|
| Host | MQTT broker | `mqtt.example.com` |
| Port | MQTT port | `1883` |
| Timeout | Connection timeout | `10s` |
| TLS | Connect over TLS (port defaults to 8883) | `true` |
| Verify TLS certificate (`verifySsl`) | `false` accepts a self-signed certificate | `false` |

By default the check publishes a test message on `topic` and waits for it to come back.

**Subscribe mode** (`mode: subscribe`) reads a device's own messages instead: it subscribes to
`topic` (wildcards allowed), publishes `requestPayload` on `requestTopic` if set, and judges the
first message it accepts.

| Option | Description | Example |
|--------|-------------|---------|
| `requestTopic` / `requestPayload` | Sent once subscribed, to make the device publish its state | `device/SN/request` |
| `waitForPath` | Skip messages that are not JSON or lack this JSONPath | `$.print.gcode_state` |
| `jsonPathAssertions` | The HTTP check's assertion tree, applied to the message | `$.state` eq `online` |
| `outputPaths` | JSONPaths whose values each result keeps, instead of the whole message | `[$.state, $.battery]` |

No accepted message before the timeout is a timeout; a failed assertion is down. See
[3D printers](../guides/3d-printers.md) for a complete example.

**Several assertions.** To require several conditions at once, wrap them in an `and` group: the
message passes only when every child passes (`or` needs one). In the form, **Add assertion** under
a first assertion puts both in an AND group, and the group's switch turns it into OR.

```yaml
jsonPathAssertions:
  type: and
  children:
    - { type: assertion, path: "$.print.gcode_state", operator: neq, value: FAILED }
    - { type: assertion, path: "$.print.nozzle_temper", operator: lt, value: "300" }
```

The values kept with `outputPaths` share an 8 KiB budget, like the raw message they replace: a path
keeps at most 100 matches, a value that does not fit becomes `…(truncated)`, and the result then
carries `valuesTruncated: true`.

**Message size limit:** in both modes, a message larger than 1 MiB makes the check down with
"the broker sent a message larger than the 1 MiB limit". The check refuses it before reading it,
so a broker cannot exhaust the worker's memory. Device status messages are a few KiB.

**Broker from an MQTT integration** (`connectionUid`): instead of its own broker settings, a
check can name an [MQTT integration](../configuration/notifications.md#mqtt) of its organization.
Ten checks on one broker then share one set of settings, and a password change is made once.

```yaml
type: mqtt
config:
  connectionUid: 0190c0de-0000-7000-8000-000000000001
  mode: subscribe
  topic: zigbee2mqtt/kitchen-sensor
```

- `connectionUid` replaces `host`, `port`, `username`, `password`, `tls` and `verifySsl`:
  setting it with any of them is refused. `topic`, `mode`, `timeout`, the subscribe-mode options
  and `tunnelCheckUid` stay on the check.
- The integration's broker URL gives the host, the port (1883, or 8883 for `mqtts://`) and TLS;
  its username, password and "Skip TLS certificate verification" apply too. Its client ID, topics,
  QoS and retain option are not used: the check keeps its own random client ID.
- The settings are read at each run, so a change on the integration applies at the next run. The
  password never appears in the check's config, and is masked in its results.
- Saving requires an enabled MQTT integration of the check's organization. If the integration is
  disabled later, or the deployment's integration policy forbids the `mqtt` type, each run reports
  an error. An integration that checks use cannot be deleted: the API answers `409` and names them.
- The checks run on agents too: the settings travel sealed to the agent.
- On the hosted service, an integration's broker URL must be a public address, so a broker on a
  private network cannot be an integration. Such a check keeps its own host settings and runs on
  an agent.
- `sp checks validate` applies the exclusivity rule offline; that the integration exists is checked
  by `POST /api/v1/orgs/:org/checks/validate` only, as for `${param:}` references.

**Usable by other checks** (`shareConnection: true`) makes the check keep its connection to the
broker open between runs, instead of opening a new one each time. Each run then probes the
broker on that connection, and reports `connectionReused`, `connectedSince` and the number of
[listening checks](#mqtt-listening) attached to it (`attachedChecks`). The connection is opened
again when it drops, when the check's settings change, or when the check has not run for two
periods.

| Constraint | Detail |
|------------|--------|
| Regions | Only the regions of SolidPing's own workers. A check that runs on a [private location](./private-locations.md) cannot share its connection yet |
| Client ID | Left empty, SolidPing generates one per connection. A fixed `clientId` works with one region only: a broker allows one connection per client ID |
| Broker from an integration | Combines with `connectionUid`: a change on the integration reopens the connection at the next run |
| Deleting, or turning the option off | Refused while listening checks use the check: move or delete them first |

### MQTT listening {#mqtt-listening}

A passive check (`mqtt-listen`) that alerts when a topic stays silent: "no message on
`sensors/boiler/temperature` for 15 minutes". It has no broker settings of its own. It listens on
the connection of an [MQTT check](#mqtt) that has **Usable by other checks** turned on, its
**broker check**, so one connection per region serves up to 200 listening checks.

The guide [Alert when an MQTT topic goes silent](../guides/mqtt-silent-topic.md) sets one up step
by step, with a screenshot of each situation.

| Option | Description | Example |
|--------|-------------|---------|
| `brokerCheckUid` | The MQTT check it listens through (same organization, `shareConnection` on) | - (required) |
| `topic` | Topic filter, `+` and `#` allowed | `sensors/+/temperature` |
| Period | The longest silence allowed | `15m` |
| `waitForPath` | Ignore messages that are not JSON or lack this JSONPath | `$.temperature` |
| `jsonPathAssertions` | The HTTP check's assertion tree, applied to each accepted message | `$.temperature` lt `90` |
| `outputPaths` | JSONPaths whose values each result keeps, instead of the whole message | `[$.temperature]` |
| `countRetained` | Count a retained message as a message. Off by default: a broker replays it to every new subscription, however old it is | `false` |

Like a [heartbeat check](#heartbeat), a listening check has no regions and its history holds two
kinds of rows: one **signal** each time its broker check runs and a message arrived since the
previous run (the latest message, its `receivedAt` time and `messagesSinceLastSignal`), and the
**verdict** SolidPing writes once per period:

| Situation | Status | Message |
|-----------|--------|---------|
| A message arrived within the period | up | `Message on time` |
| The last message failed its assertions | down | `Last message failed its assertions` |
| No message yet, but the connection has been listening for less than the period | up | `Listening on <topic>` |
| Silence for longer than the period | down | `No message on <topic> for <duration>` |
| Nothing is listening | error | `Not listening: <reason>` |

**Timings.** A message is recorded when the broker check next runs, not when it arrives, so:

- a topic counts as silent after the listening check's period **plus one period of the broker
  check**. The verdict is written once per period, so the check goes down at the first verdict
  after that: with a 15 minute period and a broker check every minute, between 16 and 31 minutes
  after the last message. A message that arrives brings the check back up when the broker check
  next runs;
- like every check, it then shows **Validating** and opens its [incident](./incidents.md) when
  the silence lasts for the confirmation period (2 minutes by default);
- a new check that has never received a message stays pending for its first two periods, like a
  [heartbeat check](#heartbeat);
- keep the listening period at least three times the broker check's period. The form warns when
  it is tighter;
- silence is counted from the moment the connection started listening on the topic, so a new
  check, or a connection that was just reopened, is given a full period before it alerts.

**Not listening** is an `error` result, never the silence message: SolidPing cannot tell
whether the device is silent when it is not listening. It is reported when the broker check is
paused, deleted, down, has stopped running or no longer shares its connection, and the reason is
in the message. Like any failing check, the listening check then shows Down and opens its own
incident. To be paged once, for the broker, when it goes down, make each listening check
[depend on](./check-dependencies.md) its broker check.

A broker check with several regions listens once per region, and a message heard by any of them
counts. The roundtrip messages that MQTT checks publish are ignored by listening checks, so a
filter as wide as `#` does not stay up because of SolidPing's own probes.

Prometheus metrics: `solidping_broker_connections{state}`,
`solidping_broker_connections_opened_total`, `solidping_broker_messages_total`,
`solidping_broker_signals_total` and `solidping_broker_takeovers_total` (a kept connection moved
to another worker).

## Telephony

### SIP (VoIP) {#sip-voip}

Monitor SIP servers used for voice/VoIP, either by checking reachability with an `OPTIONS` ping or by verifying that a user can register (`REGISTER` with digest authentication).

**Address Format:**
```
host:port
udp://host:5060
tcp://host:5060
tls://host:5061
```

| Option | Description | Default |
|--------|-------------|---------|
| Host | SIP server hostname or IP | - (required) |
| Port | SIP port | `5060` (UDP/TCP), `5061` (TLS) |
| Transport | `udp`, `tcp`, or `tls` | `udp` |
| Mode | `options` (ping) or `register` (auth) | `options` |
| Domain | SIP domain for From/To headers | same as Host |
| Username | SIP username (required for register) | - |
| Password | SIP password for digest auth (register) | - |
| Expect Status | Accepted SIP status codes for OPTIONS (e.g. `200,405`) | - |
| TLS Verify | Verify the server certificate (TLS transport) | `false` |
| Timeout | Request timeout (max `60s`) | `5s` |

- **OPTIONS mode** succeeds when the server returns a valid SIP status code (matching `expect_status` if set).
- **REGISTER mode** performs the standard two-step challenge/response and succeeds only on a final `200 OK`.

### NTP (Time Server) {#ntp-time-server}

Monitor an NTP time server. Unlike a plain UDP/123 reachability probe, this checker sends a real NTP request and judges the server **as a clock**: it confirms the server returns a valid response and reports itself healthy (stratum, leap indicator, and root distance, via the server's own self-report — no trust in the worker's clock). Two optional, opt-in thresholds let you also alert on the measured clock offset and on the server's stratum depth.

| Option | Description | Default |
|--------|-------------|---------|
| Host | NTP server hostname or IP | - (required) |
| Port | NTP UDP port | `123` |
| Version | NTP protocol version (`3` or `4`) | `4` |
| Timeout | Query timeout (max `60s`) | `5s` |
| Offset warn (ms) | Mark **warning** when the absolute clock offset exceeds this. `0` = off | off |
| Offset critical (ms) | Mark **down** when the absolute clock offset exceeds this. Must be ≥ Offset warn. `0` = off | off |
| Max stratum | Mark **down** when the server's stratum exceeds this (`1`–`15`). `0` = off | off |

- **Default verdict** = reachable **and** the server reports a usable clock. A Kiss-o'-Death (stratum 0), an unsynchronized server (stratum 16), a `LeapNotInSync` leap indicator, or an out-of-range root distance all yield **down**.
- **Clock offset is measured relative to the worker's own clock.** A worker whose clock is itself skewed will report a misleading offset, so the offset thresholds are opt-in rather than the default verdict — keep this in mind when running across a distributed worker fleet.
- Metrics exposed: clock offset, RTT, stratum, root delay, root dispersion, root distance, poll interval, and precision.

:::note Egress
NTP uses outbound **UDP port 123**, which is frequently blocked by egress firewalls. A blocked path surfaces deterministically as `down`/`timeout`.
:::

## Infrastructure

### SNMP {#snmp}

Monitor devices via SNMP protocol.

| Option | Description | Example |
|--------|-------------|---------|
| Host | Target device | `switch.example.com` |
| Community | SNMP community string | `public` |
| OID | Object identifier | `1.3.6.1.2.1.1.1.0` |
| Version | SNMP version | `2c` |
| Timeout | Connection timeout | `10s` |

### Docker {#docker}

Monitor remote Docker daemon connectivity.

:::note Private locations only on SolidPing Cloud
On SolidPing Cloud (SaaS), a docker check must run from one of your
organization's [private locations](./private-locations.md) — an agent inside
your own network. A shared SolidPing region never runs a docker check: its
worker would otherwise be handing out its own host's Docker socket to
whichever org placed the check. Point the check at your private location and
it works exactly like any other check type there. Self-hosted SolidPing is
unaffected — monitoring the local daemon is the feature there.
:::

**URL Format:**
```
docker://hostname:2375
```

| Option | Description | Example |
|--------|-------------|---------|
| Host | Docker daemon | `docker.example.com` |
| Port | Docker API port | `2375`, `2376` (TLS) |
| TLS | Enable TLS | `true` / `false` |
| Timeout | Connection timeout | `10s` |

**Daemon mode.** Leave `containerName` and `containerId` empty and the check
pings the Docker daemon itself (`/_ping`): it is up when the daemon answers, and
the output carries the daemon's API version and OS type, plus a `ping_time_ms`
metric. It is the natural parent of your per-container checks: make each
container check depend on a "Docker daemon" check, and a Docker restart raises
one alert instead of one per container. The default name and slug are
`Docker daemon` and `docker-daemon`. Daemon mode reaches the socket through the
docker client, so `/var/run/docker.sock` does **not** need to be in
`checkers.unix_socket_paths` (never put it there); the same egress rules apply as
for a container check.

**Docker socket allowlist.** A docker check (daemon or container mode) reaches
its `unix://` host through the docker client, not through
`checkers.unix_socket_paths`, so it has its own list:
`checkers.docker_socket_paths` (`SP_CHECKERS_DOCKER_SOCKET_PATHS`,
comma-separated). It defaults to `/var/run/docker.sock,/run/docker.sock`, and
uses the same rules as `checkers.unix_socket_paths`: an exact path, or a
directory prefix ending in `/`. A `unix://` host outside the list is refused at
save time (on regions this server runs) and at run time, with a down result
naming the setting; set the variable to an empty string to refuse every
`unix://` host. A [private location agent](./private-locations.md) applies its
own list. For rootless Docker or Podman, add their sockets, for example
`/run/user/1000/docker.sock` (rootless Docker), `/run/podman/podman.sock`
(rootful Podman) or `/run/user/1000/podman/podman.sock` (rootless Podman).
Container discovery applies the same list to its `unix://` endpoints.
`containerName` must be a Docker container name
(`[a-zA-Z0-9][a-zA-Z0-9_.-]*`, optionally with a leading `/`) and `containerId`
a hexadecimal container ID.

**Local socket in a container.** The default host is
`unix:///var/run/docker.sock`. The SolidPing image runs as uid `65532`, and the
host's socket is usually owned by `root:docker` with mode `0660`, so mounting it
is not enough: the check fails with `permission denied`. Add the socket's group
to the container (server or [private location agent](./private-locations.md#docker-checks-through-the-local-socket)):

```bash
stat -c %g /var/run/docker.sock   # e.g. 988
```

```yaml
services:
  solidping:
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock:ro
    group_add:
      - "988"
```

With `docker run`, use `--group-add 988`.

### LAN scan {#lan-scan}

*Since v0.73.* A `lan-scan` check lists the hosts of a network range and the
ports they have open, and suggests a check for each: a ping for a host that
answers ICMP, an HTTP or TCP check for each port of a known service. It
replaces the LAN discovery scans. A run probes nothing: it is up when the range
can be scanned where the check runs, down with the reason otherwise. The
listing is what probes the network, one chunk of 128 addresses per page, 64
probes at a time, one second a probe. See [Discovery](./discovery.md).

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `cidrs` | string[] | Yes | IPv4 CIDRs to list, up to 16,777,216 addresses in all |
| `ports` | int[] | No | TCP ports probed on every host, at most 32. Default: the common service ports |
| `discovery` | object | No | When and how the range is listed: see [Discovery](./discovery.md#discovery-settings) |

```json
{
  "cidrs": ["192.168.1.0/24"],
  "ports": [22, 80, 443],
  "discovery": { "schedule": "periodic", "period": "1h" }
}
```

On a [private location agent](./private-locations.md), a LAN listing runs only
when the agent was started with `SP_AGENT_DISCOVERY_ENABLED=true` and the range
is inside `SP_AGENT_DISCOVERY_CIDRS`. A check outside those limits is down,
with the reason. Under an [egress policy](../configuration/egress-policy.md)
that refuses private targets, the check is down too: the server does not scan
networks. A host must be missed by 4 complete listings in a row before it
counts as gone (`goneAfter`), since devices come and go. The checks promoted
from a host are autonomous: the state of the scan says nothing about them.

### systemd unit {#systemd}

Report the state of a systemd unit (a service, a timer, a socket, a mount...)
of the host SolidPing runs on: a service that listens on nothing reachable from
the network can still be watched. The check runs
`systemctl show <unit> --property=LoadState,ActiveState,SubState,Result,ActiveEnterTimestamp`,
which needs no root.

| Option | Description | Example |
|--------|-------------|---------|
| `unit` | Unit name (required). Letters, digits and `:_.@-` only, at most 256 characters. A name without a unit-type suffix gets `.service` appended | `nginx`, `app@1.service`, `backup.timer` |
| `expected_state` | `active` (default) or `inactive` (the unit must not run) | `active` |
| `timeout` | systemctl timeout, up to `30s` (default `5s`) | `5s` |

With `expected_state: active`, the check is up when the unit is `active`,
`activating` (a unit restarting under `Restart=` is not an outage) or
`reloading`, and down when it is `failed`, `inactive` or `deactivating`.
`inactive` inverts this. A unit systemd does not know (`LoadState=not-found`)
is always down, with the output "unit not found".

The output shows `state` (`ActiveState/SubState`, e.g. `active/running` or
`failed/failed`) and `result` (systemd's `Result`, e.g. `exit-code`). Metric:
`active_since_s`, the seconds since the unit became active.

```json
{ "type": "systemd", "config": { "unit": "nginx" } }
```

The check reads the systemd of the host that runs it, so SolidPing must run on
that host itself (the binary, or a systemd service). The container image
(distroless, also used for private-location agents) ships no `systemctl`: a
check run from a container, or from a host without systemd, ends in error
("systemctl not found"), not down. A container only sees the host's units when
it has a `systemctl` binary and the host's D-Bus socket
(`/run/dbus/system_bus_socket`) mounted, so install the agent as a binary or a
systemd service on the host instead.

:::note Private locations only on SolidPing Cloud
On SolidPing Cloud (SaaS), a systemd check must run from one of your
organization's [private locations](./private-locations.md) installed on the
host, and a shared region never reports on its own host. A systemd check
cannot run through an SSH tunnel either.
:::

### Host resources {#host}

Report the disk, memory and CPU usage of the host SolidPing runs on, natively:
no exporter, no SNMP daemon. All options are optional.

| Option | Description | Example |
|--------|-------------|---------|
| `diskPath` | Path whose filesystem is measured. Default `/` (the system drive, usually `C:\`, on Windows) | `/var/lib`, `D:\` |
| `diskWarningPercent` / `diskCriticalPercent` | Disk used % thresholds | `80` / `90` |
| `memoryWarningPercent` / `memoryCriticalPercent` | Memory used % thresholds (total minus available) | `85` / `95` |
| `cpuWarningPercent` / `cpuCriticalPercent` | Whole-host CPU busy %, sampled over one second | `80` / `95` |

A threshold is breached at `>=`: a warning threshold gives a warning status, a
critical one gives down. Percents are in `(0, 100]` and the warning must be below
the critical one. Every metric is stored even when it has no threshold:
`disk_used_percent`, `disk_free_bytes`, `memory_used_percent`,
`memory_available_bytes` and `cpu_percent`. The check takes at least one second
(the CPU sample). If one source cannot be read (a missing path, an unsupported
system) the result is an error naming it. One check watches one disk path: create
one check per path.

```json
{ "type": "host", "config": { "diskPath": "/", "diskWarningPercent": 80, "diskCriticalPercent": 90, "cpuCriticalPercent": 95 } }
```

- **Containers, disk.** Inside a container `/` is the overlay filesystem. Mount the
  host path read-only (e.g. `-v /:/host:ro`) and set `diskPath` to `/host`.
- **Containers, memory and CPU.** `/proc` is the host's under plain Docker, but a
  runtime that virtualises `/proc` (lxcfs) shows the container's limits.
- **Kubernetes agents.** The figures are the node's, not the pod's.
- **macOS.** Memory used % stays high by design (the system keeps RAM full of
  cache): set the memory thresholds accordingly or leave them unset.
- **Windows.** `diskPath` is a drive or folder path such as `D:\`.

:::note Private locations only on SolidPing Cloud
On SolidPing Cloud (SaaS), a host check must run from one of your organization's
[private locations](./private-locations.md) installed on the host, and a shared
region never reports on its own host. A host check cannot run through an SSH
tunnel either.
:::

### A2S Game Server (Source / Steam) {#a2s-game-server-source--steam}

Query Source-engine and Steam game servers using the Valve A2S protocol (`A2S_INFO`).

| Option | Description | Example |
|--------|-------------|---------|
| Host | Game server address | `game.example.com` |
| Port | Query port | `27015` |
| Timeout | Connection timeout | `10s` |

### Minecraft {#minecraft}

Monitor Minecraft servers (both Java and Bedrock editions), with optional player-count thresholds.

| Option | Description | Default |
|--------|-------------|---------|
| Host | Server hostname or IP | - (required) |
| Port | Server port | `25565` (Java), `19132` (Bedrock) |
| Edition | `java` or `bedrock` | `java` |
| Min Players | Alert if fewer players are online (0 = off) | `0` |
| Max Players | Alert if more players are online (0 = off) | `0` |
| Timeout | Query timeout (max `30s`) | `10s` |

The check reports online players, max players, MOTD, and version. It fails if the query fails or the player count falls outside the configured bounds.

### Pterodactyl {#pterodactyl}

*Since v0.74.* A `pterodactyl` check watches a [Pterodactyl](https://pterodactyl.io)
game server panel (or a Pelican panel, which keeps the same Client API) through
its Client API. It only reads: it never starts, stops or changes a server.

Create a **Client API key** (`ptlc_…`) in the panel, under *Account*, then *API
Credentials*. Application keys (`ptla_…`) are refused. The key is a secret: it
is encrypted at rest and never shown again.

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `url` | string | Yes | Panel URL, like `https://panel.acme.com` |
| `apiKey` | string | Yes | Client API key, secret |
| `server` | string | No | Server identifier, the 8 characters of its address in the panel. Empty: the check watches the panel itself |
| `maxCpuPercent` | int | No | Warn above this share of the server's CPU limit (0 = off) |
| `maxMemoryPercent` | int | No | Warn above this share of the server's memory limit (0 = off) |
| `maxDiskPercent` | int | No | Warn above this share of the server's disk limit (0 = off) |
| `timeout` | duration | No | Timeout of each call, at most `30s`. Default `10s` |
| `discovery` | object | No | Panel mode only: list the servers the key sees, see [Discovery](./discovery.md#discovery-settings) |

**Panel mode** (no `server`). The check is up when the panel answers and accepts
the key, and reports how many servers the key can see. Turn on discovery to
list them: each server is suggested as a server check on the same panel
(it depends on the panel check) and, when its egg tells the game, as a
[Minecraft](#minecraft) or [A2S](#a2s-game-server-source--steam) check on its
default allocation (autonomous: players reach the game whatever the panel
does). Other games get no game check, since their query port is not the game
port; the server check still covers them. A server check promoted from the
listing takes the panel check's API key. That works only when the key was
stored by the server: a key encrypted in the browser for a private location
cannot be copied, and the server check is then created by hand.

**Server mode** (`server` set). The state the panel reports decides:

| Panel reports | Result |
|---|---|
| `running` | up, or warning when a usage threshold is passed |
| `starting`, installing, transferring, restoring a backup, node under maintenance | warning |
| `stopping`, `offline`, suspended, installation failed | down |

The check records the CPU (in percent of one core), memory and disk in use and
the uptime as metrics. A resource without a limit in the panel is never
compared with its threshold.

```json
{
  "url": "https://panel.acme.com",
  "apiKey": "ptlc_...",
  "server": "1a2b3c4d",
  "maxMemoryPercent": 90
}
```

### Freebox Line (xDSL / FTTH) {#freebox-line-xdsl--ftth}

Monitor the quality of a Freebox broadband line (xDSL or FTTH) through the Freebox OS API. The check connects via a stored **Freebox integration connection** rather than a direct address.

| Option | Description | Default |
|--------|-------------|---------|
| Connection | Reference to a `freebox` integration connection | - (required) |
| Link Type | `xdsl` or `ftth` | - (required) |
| Min Sync Rate (down) | Minimum downstream sync rate, kbps (xDSL) | `0` (off) |
| Min SNR Margin (down) | Minimum downstream SNR margin, dB (xDSL) | `0` (off) |
| Max Attenuation | Maximum downstream attenuation, dB (xDSL) | `0` (off) |
| Max CRC Errors | Maximum CRC errors per run (xDSL) | `0` (off) |
| Min / Max RX Power | Optical receive power bounds, mW (FTTH) | `0` (off) |

The check reports sync rates, SNR, attenuation, CRC counts (xDSL) or optical power and SFP details (FTTH), and fails when the WAN is down, the link is not trained, or any configured threshold is violated.

### Kubernetes (Workload Replica Health) {#kubernetes-workload-replica-health}

Monitor a Kubernetes workload's replica health — the structural analog of how the Docker check mirrors a container's HEALTHCHECK. The check connects via a stored **Kubernetes cluster connection** (an integration of type `kubernetes`) referenced by UID, never an inline credential.

| Option | Description | Default |
|--------|-------------|---------|
| Cluster (`clusterUid`) | Reference to a `kubernetes` integration connection | - (required, or `inCluster`) |
| In-cluster (`inCluster`) | `true` to read the cluster the worker runs in instead: see [From an agent in the cluster](#kubernetes-in-cluster) | `false` |
| Namespace | Workload namespace | - (required) |
| Kind | `Deployment` or `ReplicaSet` | - (required) |
| Name | Workload name | - (required) |
| Timeout | Per-execution API timeout (max 60s) | `10s` |

**Status semantics** (ready vs. desired replicas):

- **Up** — `readyReplicas == desiredReplicas` and `desiredReplicas > 0`.
- **Warning** — `0 < readyReplicas < desiredReplicas` (mid-rollout or partially degraded), or `desiredReplicas == 0` (intentionally scaled to zero — surfaced, not paged).
- **Down** — `readyReplicas == 0` with `desiredReplicas > 0`, a stuck rollout (Deployment `Progressing=False` / `ProgressDeadlineExceeded`), or the workload no longer exists.

Outputs include the namespace, kind, name, container images, and workload conditions; metrics include `desiredReplicas`, `readyReplicas`, `availableReplicas`, `updatedReplicas`, and `unavailableReplicas`.

#### Cluster connection

Register a cluster once under **Integrations → Kubernetes** (it is a data source, not a notification channel). Three authentication modes:

- **API server + token** — an API server URL plus a bearer token (typically a service-account token), optionally a CA certificate (or skip TLS verification).
- **Kubeconfig** — paste a full kubeconfig that resolves to an API server and credentials. Its user entry must carry static credentials (token, client certificate, username/password): a kubeconfig whose user has an `exec` credential plugin or an `auth-provider` block is rejected on save and refused when used, because those make the server run a command. Generate a service-account token instead (`kubectl create token <sa>`).
- **In-cluster** — when SolidPing itself runs as a pod in the target cluster, it uses the mounted service-account token; no credentials are stored. Disabled unless the operator sets `SP_K8S_ALLOW_IN_CLUSTER=true` (self-hosted only): without it, saving an in-cluster connection is rejected and an existing one fails when used.

The token / kubeconfig is stored **encrypted** (AES-256-GCM) in the connection's private settings and is never returned to the dashboard. Use **Test connection** to confirm the credentials work — it calls the cluster's `/version` endpoint.

#### Required RBAC

The connection only needs read access to the monitored workloads. Bind a read-only `ClusterRole` to the service account whose token you register:

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: solidping-readonly
rules:
  - apiGroups: ["apps"]
    resources: ["deployments", "replicasets"]
    verbs: ["get", "list"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: solidping-readonly
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: solidping-readonly
subjects:
  - kind: ServiceAccount
    name: solidping
    namespace: solidping
```

#### From an agent in the cluster {#kubernetes-in-cluster}

When the SolidPing server cannot reach the cluster's API (a private endpoint), run a [private-location agent](./private-locations.md#kubernetes) in the cluster and pin the check to its location. The check sets `inCluster` instead of `clusterUid`:

```json
{ "inCluster": true, "namespace": "kube-system", "kind": "Deployment", "name": "coredns" }
```

The agent uses the service account of its own pod, so no token is created, stored or sent to the server. On the agent's Deployment:

- set `serviceAccountName` to the account bound to the `ClusterRole` above;
- set `SP_K8S_ALLOW_IN_CLUSTER=true`. Without it the agent refuses in-cluster checks. Any member who can create checks on that location can then read what the service account can: keep it read-only.

Discovery works the same way, and the checks it suggests are in-cluster too. A check that names a cluster connection (`clusterUid`) cannot run on a private location: the connection's credentials stay on the server.

> Kubernetes discovery (enumerating workloads automatically) builds on this same connection and additionally needs `get`/`list` on `services`, `endpoints`, and `ingresses` (and `nodes`); grant those too if you plan to use it.

## Metrics

### Prometheus Metric {#prometheus-metric}

Alert on a **number a target reports about itself** rather than on whether it
answers. Every other check type answers "is it up?"; this one answers "is the
value still acceptable?" — a queue depth, a free-disk gauge, an open-file-descriptor
count, an error rate. It works against any endpoint that speaks the Prometheus
text exposition format (most Go, Java, Python and Rust services expose one at
`/metrics`), and against a Prometheus server itself via PromQL. No Prometheus +
Alertmanager stack is required.

| Option | Description | Default |
|--------|-------------|---------|
| URL | Metrics endpoint (scrape) or Prometheus server base URL (promql) | - (required) |
| Mode | `scrape` or `promql` | `scrape` |
| Metric | Series name to select (scrape mode) | - (required in `scrape`) |
| Labels | Label/value pairs the series must carry (subset match, scrape mode) | none |
| Query | PromQL instant query (promql mode) | - (required in `promql`) |
| Operator | `>`, `>=`, `<`, `<=`, `==`, `!=` | `>` |
| Warning Value | Threshold that yields **Warning** (amber, counts as up, never pages) | unset |
| Critical Value | Threshold that yields **Down** (pages) | unset |
| Match | What to do when several series match: `single`, `min`, `max`, `sum`, `avg` | `single` |
| On Missing | Status when nothing matches: `down`, `warning`, `up` | `down` |
| Headers | Extra request headers (bearer / basic auth) | none |
| Timeout | Per-execution request timeout (max 60s) | `15s` |

At least one of **Warning Value** / **Critical Value** must be set. `0` is a
perfectly legal threshold — "alert when free slots reach 0" is written as
`warningValue: 0`, and it is honoured as a real threshold, not read as "unset".

#### Modes

**`scrape`** fetches the URL, parses the exposition format, and picks the series
named by **Metric** whose labels contain every configured label/value pair
(extra labels on the series are fine). Histograms and summaries need no special
handling: address them through the flattened series names Prometheus itself
exposes — `<name>_sum`, `<name>_count`, `<name>_bucket` (with an `le` label), or
`<name>` with a `quantile` label.

```json
{
  "url": "https://app.example.com/metrics",
  "mode": "scrape",
  "metric": "process_open_fds",
  "labels": { "instance": "app-1" },
  "operator": ">",
  "warningValue": 800,
  "criticalValue": 1000
}
```

**`promql`** treats the URL as a Prometheus server base URL and runs an instant
query against `{url}/api/v1/query`. Scalar and instant-vector results are
accepted; a **matrix (range) result is rejected** — a range returns a series of
points over time, not one current value, so use an instant query.

```json
{
  "url": "https://prometheus.example.com",
  "mode": "promql",
  "query": "sum(rate(http_requests_total{code=~\"5..\"}[5m]))",
  "operator": ">",
  "warningValue": 1,
  "criticalValue": 10
}
```

#### Threshold semantics

The check fires when `value <operator> threshold` is true:

- **Critical breached → Down** (pages, opens an incident).
- Otherwise **warning breached → Warning** (amber; counts as up for availability,
  aggregates to Degraded, does **not** open an incident).
- Otherwise **Up**.

A check with only a **Warning Value** is valid and can never page — the same
contract as `warningDays` on the [Domain](#domain-expiration) and
[SSL](#ssltls-certificate) checks. Use it for "I want to see this, not be woken
by it".

The operator points the thresholds. For `>` / `>=` (something growing too big),
Critical must be **greater than or equal to** Warning. For `<` / `<=` (something
shrinking too far) the ordering reverses — this is the free-disk shape:

```json
{
  "url": "https://app.example.com/metrics",
  "mode": "scrape",
  "metric": "node_filesystem_avail_bytes",
  "labels": { "mountpoint": "/" },
  "operator": "<",
  "warningValue": 10737418240,
  "criticalValue": 2147483648
}
```

That check warns below 10 GiB free and pages below 2 GiB. `==` and `!=` accept a
**Critical Value only** — there is no ordering between two equality targets, so a
warning tier would be meaningless and is rejected at validation time.

#### Multiple matching series

By default (`match: single`) a selector that matches more than one series is an
error result, not a silent pick — an ambiguous selector is a configuration bug,
and guessing would grade an arbitrary series. Either narrow the selector with
labels, or choose an explicit aggregation: `min`, `max`, `sum` or `avg`.

#### Missing metrics

`onMissing` decides what an absent metric (or an empty PromQL vector) means.
The default is `down`: a metric that vanished usually means the target is
broken, not healthy. Use `warning` when the metric is expected to be absent
occasionally, or `up` when its absence is genuinely fine.

#### Counters and rates

This check reads whatever value is exposed, right now. It performs **no
client-side rate computation** — a rate needs state between executions, which is
explicitly out of scope. A raw counter (`http_requests_total`) only ever grows,
so thresholding it directly is rarely what you want. For rates, use `promql`
mode and let Prometheus do the work: `rate(http_requests_total[5m])`.

#### Graphing

Every execution records the resolved value as a `value` metric, so the check
page graphs the monitored number over time and rolls it up like any latency
metric — that history is half the point of the check type.

#### Limits

Scrape responses are capped at **5 MB**. A larger body is **refused** with an
explicit error naming the cap — never truncated: a half-read exposition body
still parses, and would then be graded as a wrong-but-plausible value. If your
`/metrics` output is that big, narrow the endpoint or switch to `promql` mode,
where the query bounds the response.

#### Redirects

Redirects are followed for up to 10 hops. A hop to another origin (another
host or port, or an `https` → `http` downgrade) carries none of the configured
`headers`, nor `Authorization`, `Proxy-Authorization`, `Cookie` or `Referer`:
the credentials stay with the endpoint you configured. The names (never the
values) of the headers withheld are listed in the
`redirect_dropped_secret_headers` output. A same-origin redirect keeps them.

## Special Check Types

### Heartbeat {#heartbeat}

Passive monitoring that expects incoming pings at regular intervals. Instead of SolidPing checking a service, the service pings SolidPing to report it's alive.

:::tip Microcontrollers and cellular modems
A device with no room for a TLS stack can push the same heartbeat over raw TCP
or UDP, one line per beat, optionally HMAC-signed and carrying battery volts or
RSSI as metrics. See [Embedded devices (TCP/UDP)](./embedded-push.md).
:::

| Option | Description | Default |
|--------|-------------|---------|
| Period | Expected ping interval | `60s` |

There is no separate grace setting. The rule is:

- the check is **up** while the last beat is at most **1× the period** old;
- a `running` beat (a job that said "I started") is allowed **2× the period**
  before it reads as a run that never completed;
- a **new** check that has never received a beat stays **pending** for its
  first **2 periods**, so deploying the sender a few minutes after creating the
  check does not page anyone. After that it is down until the first beat.

**Heartbeat checks have no regions.** They make no outbound request, so
SolidPing evaluates them itself, once per period, independently of any region
or agent. A region list sent through the API, MCP or a config-as-code file is
accepted and ignored.

**Use cases:**
- Cron job monitoring
- Backup completion verification
- Batch process health checks
- IoT device connectivity

Each ping's caller metadata (User-Agent header, source IP, and HTTP method)
is recorded and shown on that ping's result detail page — useful for
confirming which script or host is actually pinging the check.

#### Two kinds of result rows {#heartbeat-result-rows}

A heartbeat check's result history interleaves **two** kinds of row, and they
mean different things:

| | **Beat** (signal row) | **Scheduler evaluation** |
|---|---|---|
| Written when | your caller pings the check | every period |
| Written by | the heartbeat endpoint | SolidPing's evaluator |
| Region | none | none |
| Output keys | `message`, plus `userAgent` / `remoteAddr` / `httpMethod` / `data` when the caller supplied them | `evaluation: true`, `lastSignalAt`, `lastSignalResultUid`, plus `overdueBy` or `runStarted` where they apply |

**`evaluation: true` is the reliable way to tell them apart.** An ingested beat
never carries it, so its absence means the row is a real signal. In the
dashboard, evaluation rows carry a muted "Evaluation" badge in the Recent
Results table and a "Scheduler evaluation" card — with a link to the beat they
looked at — on the result detail page.

So a ping is usually followed, at the check's next tick, by a second row: the
evaluation confirming it arrived on time. That row having no caller metadata
is expected, since nothing called in at that moment. In the dashboard it says
"Evaluated by SolidPing every period".

Evaluation messages:

| Situation | Message |
|---|---|
| The last beat was `up` and arrived within the period | `Heartbeat on time` |
| The last beat was `up` but is now older than the period | `Heartbeat overdue` |
| The last beat reported failure (`?status=down`) | `Last heartbeat reported failure` |
| The last beat reported an error (`?status=error`) | `Last heartbeat reported error` |
| A `running` beat is still inside the 2× period grace window | `Run in progress` |
| A `running` beat exceeded that window | `Run started but never completed` |
| No beat on record at all | `No heartbeat received` |

:::note Raw retention
The evaluation reads the newest stored beat. Raw results are kept for a limited
window (24 h by default) before being rolled up, so a check that has been silent
for longer than that has no beat left to point at and its evaluations read
`No heartbeat received` — the same message a check that was never pinged gets.
:::

The keys above are part of the documented API surface: anything reading
`output` from `GET /api/v1/orgs/{org}/results` or through the MCP server
(`list_results`, `diagnose_check`) sees them, and should branch on
`evaluation` rather than on the message text.

**Sending the token.** The dashboard generates a `?token=` URL that works
everywhere, but the token can also travel as an `Authorization: Bearer`
header instead — useful when you'd rather not put a secret in a URL (proxy
and CDN access logs, shell history, `Referer` headers). Both forms are
accepted forever; if a request supplies both, the header wins.

```bash
# Query string (works everywhere, including a bare browser tab)
curl "https://your-solidping.example.com/api/v1/heartbeat/default/my-cron-job?token=<TOKEN>"

# Authorization header (keeps the token out of logs and URLs)
curl -H "Authorization: Bearer <TOKEN>" \
  "https://your-solidping.example.com/api/v1/heartbeat/default/my-cron-job"
```

**Structured body.** A JSON body's `message` key still becomes the ping's
message exactly as before. A `durationMs` key — a number of milliseconds,
between 0 and 604 800 000 (7 days) — becomes the result's response time,
feeding the check's response-time chart just like an active probe's
measured duration; an invalid value (wrong type, negative, or over the cap)
is ignored for that purpose but still shown in the "Data" card below, so you
can see exactly what was sent. Any other keys in the body are stored
alongside it and shown in that "Data" card on the result detail page — handy
for a CI run URL, commit SHA, record count, or batch ID. The body is capped
at 8 KiB; malformed JSON is tolerated (the ping is still recorded with an
empty message), but an over-cap body is rejected with `400`.

```bash
curl -X POST -H "Authorization: Bearer <TOKEN>" \
  -H "Content-Type: application/json" \
  -d '{"message":"backup completed","durationMs":42000,"recordCount":18234,"runUrl":"https://ci.example.com/runs/512"}' \
  "https://your-solidping.example.com/api/v1/heartbeat/default/my-cron-job"
```

#### Monitoring GitHub Actions

Your nightly workflow can stop running and nobody notices. GitHub already
emails you when a workflow *fails*, but it has no way to tell you a scheduled
workflow never *ran* at all — and GitHub **auto-disables scheduled workflows
after 60 days of repository inactivity**, silently. A broken cron expression,
a renamed default branch, or a deleted secret can just as easily stop a
schedule from firing, with zero notifications either way. This is exactly the
gap a heartbeat check closes: its `period` is an assertion about
*absence* — "if no ping arrives in time, open an incident" — which no
notify-on-failure system can make.

[`fclairamb/solidping-action`](https://github.com/fclairamb/solidping-action)
wraps the ping in one step, mapping the job's outcome to the right heartbeat
status and building an actionable message (run URL, workflow name, run
number, commit SHA, actor) from the `github` context:

```yaml
- uses: fclairamb/solidping-action@v1
  if: always()
  with:
    org: acme
    check: nightly-backup
    token: ${{ secrets.SOLIDPING_HEARTBEAT_TOKEN }}
    status: ${{ job.status }}
```

`status` should always be `${{ job.status }}`; the action maps it to
SolidPing's vocabulary:

| `job.status` | Heartbeat status |
|---|---|
| `success` | `up` |
| `failure` | `down` |
| `cancelled` | no ping sent |
| anything else | `error` |

This is for **`on: schedule` workflows only** — not push-triggered CI. A
heartbeat's `period` is meaningful for a cron job that's expected to run
every N minutes; a push-triggered job has no period, so a quiet repo with no
pushes for a few days would trip the grace window and page someone for
nothing. Reporting push-triggered CI failures is a different, useful feature,
but it isn't this one.

### Private Location Liveness {#private-location-liveness}

Watches the agents of one of your [private locations](./private-locations.md).
SolidPing creates one for every private location, named
`Private location: <name>` with the slug `private-location-<slug>`. You do not
create it yourself.

| Situation | Status | Output |
|---|---|---|
| every active agent seen in the last 5 minutes | Up | `2 agents connected` |
| some agents seen, some not | Warning | `1 of 2 agents offline: office-2 last seen 13:41 UTC` |
| no agent seen in the last 5 minutes | Down | `No agent connected since 13:41 UTC` |
| no agent enrolled yet | Pending | nothing is written, no incident |

"Seen" is the agent's last contact with SolidPing (connect, the 25 s keepalive,
a claim or a result). The 5-minute window absorbs reconnect blips. When the
location's last agent disconnected, the Down result also names why: ping
timeout, revoked, server shutdown or error.

It is a normal check in every other way: confirmation and recovery periods,
escalation policy, integrations (the org defaults are attached on creation),
maintenance windows for planned agent upgrades, status pages, SLOs and history.

- **No regions.** SolidPing evaluates it itself, every period (default 1
  minute), never inside the location it watches.
- **Free.** It does not count toward your check quota or your checks-per-minute
  limit.
- **Editable:** period, escalation policy, integrations, confirmation and
  recovery periods. The location it watches cannot be changed, and it can only
  point at one of your own private locations.
- **Opting out:** disable it, or delete it. Deleting it is remembered: SolidPing
  will not recreate it, and the Private Locations page shows "Liveness monitor
  off" with a button to turn it back on. Deleting the location deletes its
  monitor.

### JavaScript {#javascript}

Custom monitoring scripts with arbitrary logic, run against a real sandboxed
JS engine once per execution: log in through a form and hold a session,
chain a bearer-token login into an authenticated call, or aggregate several
checks into one result.

Minimum period: `30s` (default `1m`) — see [Check Intervals](#check-intervals).

**Use cases:**
- Complex multi-step API workflows
- Custom business logic validation
- Conditional checks based on time or state
- Aggregating multiple checks into one
- **Login flow verification** — a `js` check can drive a real headless-Chrome
  page (fill the form, click, assert on what rendered) through its `browser`
  API; a script that opens one runs at the browser check's `1m` floor

**Where a credential goes, how `http` and `http.session()` work, the full
`solidping.*`/`base64`/`browser`/`console` API, and full tested examples
(bearer-token chaining, a cookie-jar login, a real-browser form login, Basic
auth, cleanup workflows, sub-check aggregation) are on their own page:**
[**JavaScript checks →**](./javascript-checks.md)

### Browser {#browser}

Headless browser-based monitoring using a real browser engine.

Minimum period: `60s` (default `5m`) — a headless-browser run costs several
seconds, so faster periods would occupy a monitoring slot continuously. See
[Check Intervals](#check-intervals).

**Use cases:**
- Single-page application monitoring
- Visual regression detection
- JavaScript-rendered content checks

A browser check **loads a page**: navigate, optionally wait for a selector,
optionally match a keyword. It has no click and no typing. To *drive* the page
— fill a form, click, assert on the result — write a
[`js` check and use its `browser` API](./javascript-checks.md#browser).

#### Where Chrome comes from

The SolidPing image is distroless and deliberately ships **no browser** — a
browser check drives a Chrome that lives outside the SolidPing process. There
are two ways to give it one, and nothing is ever downloaded at runtime.

**1. Remote Chrome over CDP (recommended, and the only option in containers).**
Point the worker at a long-lived headless Chrome speaking the Chrome DevTools
Protocol:

| Setting | Environment variable | Meaning |
|---|---|---|
| `checkers.browser.cdp_url` | `SP_CHECKERS_BROWSER_CDP_URL` | Websocket/HTTP address of the CDP endpoint, e.g. `ws://browser:9222` |
| `checkers.browser.chrome_path` | `SP_CHECKERS_BROWSER_CHROME_PATH` | Local Chrome binary for the fallback below |
| `checkers.browser.no_sandbox` | `SP_CHECKERS_BROWSER_NO_SANDBOX` | Start the local Chrome with `--no-sandbox` (default `false`). See the fallback below |

Each execution opens a fresh **isolated (incognito) browser context and tab**,
torn down afterwards, so consecutive checks never share cookies, storage or a
service worker. Because the browser process is already running, the measured
duration no longer includes Chrome's ~1s cold start.

The expected deployment shape is a **sidecar next to each checks worker** —
`chromedp/headless-shell`, pinned to a tag so every region runs the same Chrome
version, reached over localhost. In Docker Compose that is an extra service; see
[Docker Compose installation](../installation/docker-compose.md#browser-checks-headless-chrome).
In Kubernetes it is a second container in the worker Pod with
`SP_CHECKERS_BROWSER_CDP_URL=ws://127.0.0.1:9222`.

If the endpoint is unreachable, the check reports an **error** — never "down".
Your monitored site is not implicated by your browser sidecar being down, and
SolidPing will not raise a false incident for it. The `browser` capability
(below) also drops on the next worker heartbeat.

The same sidecar now serves `js` checks too: a script's
[`browser` API](./javascript-checks.md#browser) opens its page through this
endpoint, under the same slot cap and the same isolated context. Give every
region that runs `js` checks one, or pin browser-using scripts to regions whose
capability list shows `browser` — a `js` check is scheduled as a `js` check and
is not routed to a browser-capable region for you.

**3. The `-chrome` image.** `ghcr.io/fclairamb/solidping:latest-chrome` is the
release image with a headless Chrome inside and
`SP_CHECKERS_BROWSER_CHROME_PATH` already set: `docker run` is enough, see
[Docker installation](../installation/docker.md#browser-checks).

**2. Local Chrome binary (fallback).** With no `cdp_url` configured, SolidPing
executes a locally installed Chrome/Chromium: `chrome_path` if set, otherwise
the usual binary names (`google-chrome`, `chromium`, `chromium-browser`, …).
This is the zero-config path on a developer laptop and an opt-in for agents
installed on a host that already has Chrome. SolidPing never downloads a
browser.

That Chrome keeps its **sandbox**: a browser check loads pages SolidPing does
not control, and the sandbox is what stops a renderer exploit from running as
the SolidPing (or agent) user. If Chrome cannot sandbox itself on the host, the
check fails with an error naming the fixes: use the `-chrome` image or a
separate CDP container, or, only if every check author and every checked site
is trusted, set `SP_CHECKERS_BROWSER_NO_SANDBOX=true`.

#### Concurrency

At most **4 browser executions run at a time per worker** — a browser execution
costs orders of magnitude more than a network probe, and an unbounded pool of
tabs would starve the sidecar. A fifth execution waits for a slot inside its own
timeout budget and reports a timeout if none frees up. A `js` script holding a
page counts as one of the four, for as long as it holds it. Space browser checks out,
or add workers, rather than lowering their period.

#### Screenshots {#browser-screenshots}

Turn on **Screenshot on failure** (`screenshot: true`) and a run that ends
`down` or `timeout` captures a WebP image of the page. The capture is taken a
moment after the check decided the page was unhealthy, from the region that ran
it, so treat it as evidence rather than as the exact failing frame.

Every browser check loads the page in a **1280x800** desktop window, and the
screenshot shows that first screen only, not the full page. A failure further
down (a missing keyword in the footer, a `waitSelector` target below the fold)
is not visible in the image; the check's error output still names it.

The check page has a **Screenshots** card (browser and `js` checks only). It
shows the latest capture, when and from which region it was taken, and a link
to its incident when it has one. Older captures sit in a strip underneath. Click
any image to open it full size. The card lists:

- the screenshot of each incident the check opened or reopened;
- the captures of failing runs that opened no incident: a run inside the
  confirmation period, a blip that recovered before it elapsed, a failure in a
  single region, or a run of an outage whose incident already has its onset
  capture. A check keeps its last **5** of these; the sixth replaces the oldest.
  Deleting the check deletes them.

**Capture now.** The button on the card runs the check once, right away, from
one of its regions (on a private location, the location's agent runs it), with
the screenshot forced whatever the result, even when the page is healthy and
even when **Screenshot on failure** is off. The run is recorded like any other
run. The capture appears on the card a few seconds later and counts toward the
same 5. It is limited to one capture per check per minute and 20 per
organization per hour. A private location running an agent older than this
feature runs the check but does not force the capture. If the run finishes
without a screenshot (the capture failed or timed out, the browser was
unreachable, or a `js` script never called `page.screenshot()`), the card stops
waiting and shows why.

Screenshots are visible to every member of the organization who can see the
check, and never on a status page, a badge or a subscriber notification.

#### Region capability

Workers self-report a `browser` capability (a reachable CDP endpoint, or a local
binary), aggregated per region alongside `ipv4`/`ipv6`. Creating or editing a
browser check in a region whose live workers report no browser produces a
**warning** naming a region that does have one — the check is still saved and
still runs. A region with no live worker, or served by an agent predating the
probe, reports `unknown` and never warns.

## Common Options

All check types support these common options:

| Option | Description | Default |
|--------|-------------|---------|
| `name` | Display name | - |
| `description` | Description | - |
| `enabled` | Enable/disable check | `true` |
| `period` | Check interval | `60s` for most types (for example `5m` for DNS, `6h` for SSL) |
| `timeout` | Request timeout | Depends on the type |
| `regions` | Worker regions to run from | Automatic placement on 2 regions, see [Region placement](./region-placement.md) |
| `confirmationPeriodSeconds` | Seconds of failures before an incident opens (`0` = on the first failure) | `120` |
| `recoveryPeriodSeconds` | Seconds of passing results before the incident resolves (`0` = on the first success) | `120` |
| `reminderIntervalSeconds` | Re-notify the channels every this many seconds while an incident is open and unacknowledged: `0` off, or `900` to `86400`. See [Reminders](./incidents.md#reminders) | `null` (organization default, itself off) |
| `ipVersion` | Address family to probe over (`auto`, `ipv4`, `ipv6`) | `auto` |
| `inverted` | Report a succeeding check as down and a failing one as up — see [Inverted result](#inverted-result) | `false` |

Escalation, checks with several regions (`failQuorum`) and flap backoff: see
[Incidents](./incidents.md#thresholds).

### IP version

**An IPv4 check does not verify IPv6 reachability.** By default a check resolves
its target and probes exactly one address — whichever family it lands on first.
So a dual-stack host whose IPv6 path is broken (a missing AAAA record, a firewall
rule that was never added for v6, a dead v6 route, a load balancer listening on
v4 only) keeps reporting **up** while every IPv6 user is down.

Set `ipVersion` to pin the check to a family, or pick it under **Advanced → IP
version** in the dashboard:

| Value | Meaning |
|--------|---------|
| `auto` (default) | No constraint — probe one address, exactly as before this option existed. Unchanged behaviour for every check that does not set it. |
| `ipv4` | Probe over IPv4 only. Fails if the target publishes no A record. |
| `ipv6` | Probe over IPv6 only. Fails if the target publishes no AAAA record. |

The family a probe actually used is reported back as the `ip_version` field of
the result output, and shown on the check detail page — so an `ipVersion: ipv6`
check that reports `ip_version: ipv6` is real, verified IPv6 coverage.

**Fallback warning.** With `auto`, a dual-stack target whose preferred family
failed (dial error) or stayed silent for over one second while the other family
answered is reported as a **warning** (shown as *degraded* once aggregated; it
still counts as up) instead of up. The result output carries
`ip_fallback: {"failed": "ipv6", "reason": "timeout", "after_ms": 1200}` and the
message `IPv6 unreachable from this region, answered over IPv4`. A probe that is
down for another reason keeps its status (the field is still recorded), and a
check pinned to a family never gets this warning. It applies to the HTTP check
and the Prometheus check.

**One check covers one family.** `auto` means "pick one", not "probe both" — this
is a deliberate difference from Better Stack, where an unset value monitors both.
To cover both families, create two checks on the same target, one pinned to each;
the [Better Stack importer](./migrate/from-better-stack.md) warns when a monitor relied on that
default.

Supported on `http`, `tcp`, `udp`, `icmp`, `ssl`, `ssh`, `smtp`, `imap`, `pop3`
and `dnsbl` (where only `auto`/`ipv4` are accepted — DNS blocklists are indexed
by IPv4 address). The dashboard only shows the option on types that support it,
driven by `supportsIpVersion` on `/api/v1/orgs/{org}/check-types`.

**`dns` checks do not take `ipVersion`** and reject it. For a DNS check the
option could mean either "which record types to assert on" or "which transport to
reach the nameserver over" — two different features. Use the `dns` check's own
`record_type` (`A` / `AAAA`) to assert on records.

**Tunneled checks do not take `ipVersion` either** and reject the pair. A
[tunneled check](./tunnels.md) is resolved and dialed on the far side of the
bastion, so the address family is the tunnel's to choose — pinning it here could
only ever be a claim the worker cannot honor.

**When a worker has no IPv6.** A check pinned to a family the worker itself
cannot originate fails with an explicit error saying so — it names the worker's
missing egress rather than blaming the target. If you see it, change the check's
region rather than investigating your service.

### Unix sockets {#unix-sockets}

A service that only listens on a Unix socket (a web app on `/run/app/app.sock`,
Redis on `/run/redis/redis.sock`, Postgres in `/var/run/postgresql/`) can be
monitored by the usual check of its protocol, with a socket path in place of the
host and port.

| Check | Field | URL form |
|-------|-------|----------|
| [TCP](#tcp) | `socket` | `unix:///run/app/app.sock` |
| [HTTP](#http) | `unix_socket` | `http+unix:///run/app/app.sock:/health` |
| [Redis](#redis) | `socket` | `redis+unix:///run/redis/redis.sock?db=0` |
| [PostgreSQL](#postgresql) | `socket` (the socket file, e.g. `/var/run/postgresql/.s.PGSQL.5432`, not the directory) | `postgres+unix:///var/run/postgresql/.s.PGSQL.5432?dbname=app&user=monitor` |
| [MySQL](#mysql) | `socket` (e.g. `/run/mysqld/mysqld.sock`) | `mysql+unix:///run/mysqld/mysqld.sock?user=monitor&db=app` |
| [MongoDB](#mongodb) | `socket` (e.g. `/tmp/mongodb-27017.sock`) | `mongodb+unix:///tmp/mongodb-27017.sock?db=admin` |
| [SMTP](#smtp) | `socket` (a local MTA's submission socket; no STARTTLS or implicit TLS) | `smtp+unix:///run/postfix/submission.sock` |

The feature is **off by default**. An operator turns it on by listing the
sockets checks may reach in `checkers.unix_socket_paths`
(`SP_CHECKERS_UNIX_SOCKET_PATHS`, comma-separated): exact socket paths, or
directory prefixes ending in `/`. A path outside the list is refused when the
check is saved and again when it runs. Paths must be absolute and clean (no
`..`); abstract sockets (`@name`) are not supported.

- **Shared regions on SaaS refuse sockets.** A socket check must be pinned to
  one of your [private locations](./private-locations.md). The agent then
  applies its *own* `SP_CHECKERS_UNIX_SOCKET_PATHS`, not the server's.
- **The egress guard refuses sockets**: a worker that blocks private targets
  never opens one, and neither does an SSH-tunneled check.
- **Permissions**: the SolidPing process needs read and write permission on the
  socket file. A missing file reports `ENOENT`, a dead service `ECONNREFUSED`,
  a permission problem `EACCES`.
- **A host is never a path.** The PostgreSQL `host` must be a hostname or an
  IP address: a directory (`/var/run/postgresql`) or an `@name` is refused, and
  a local socket goes through `socket` plus the allowlist. No check opens a
  socket from its host field, even for a row saved before this rule.
- **Containers**: a SolidPing running in a container only sees the sockets
  mounted into it. Mount the socket's **directory** (`-v /run/app:/run/app`),
  not the socket file (`-v /run/app/app.sock:/run/app/app.sock`): a service
  that restarts deletes its socket and creates a new one, and a single-file
  bind mount keeps pointing at the old, dead one. The check then reports
  `ECONNREFUSED` until the container restarts, even though the service is
  back. SolidPing itself opens a fresh connection on every run.
- The dashboard only offers the socket target once the allowlist is set, or on a
  check pinned to private locations only.

:::danger
Never allowlist `/var/run/docker.sock`, a directory holding it, or `/run/`. One
request on the Docker socket is root on the host, and the allowlist applies to
every member who can create a check.
:::

### Tunnel {#ssh-tunnel}

Every **TCP-based** check type can dial its target through a
[tunnel check](./tunnels.md) — set `tunnelCheckUid` to a reference to an `ssh`
check that has `expected_fingerprint` set or to a `socks5` check, or pick it
under **Advanced → Run through a tunnel** in the dashboard. A tunnel check can
itself be tunneled, up to 4 hops ([chained tunnels](./tunnels.md#chained-tunnels)).
This covers the classic bastion use cases (a database or broker on a private
network): `http`, `tcp`, `ssl`, `websocket`, `grpc`, `postgresql`, `mysql`,
`mssql`, `oracle`, `clickhouse`, `redis`, `mongodb`, `rabbitmq`, `kafka`, `mqtt`,
`smtp`, `imap`, `pop3`, `ftp`, and the tunnel checks themselves, `ssh` and
`socks5`.
A [`js` check](./javascript-checks.md#running-through-an-ssh-tunnel) can tunnel
too: its `http.*` and socket handles are dialed through the tunnel, but a
sub-check of an unlisted type or `browser.open()` is refused rather than run
from the worker's own network.

UDP- and ICMP-based types (`icmp`, `udp`, `ntp`, `snmp`, `dns`, `dnsbl`, `sip`,
`a2s`) cannot tunnel — an SSH `direct-tcpip` forward and a SOCKS5 `CONNECT` are
TCP only. The dashboard only shows the option on types that support it, driven
by `supportsTunnel` on `/api/v1/orgs/{org}/check-types`.

### Inverted result {#inverted-result}

*Since v0.75.*

Some checks describe the state that should **not** happen: a port that must
stay closed, a host that must stay unreachable, a process that must not be
running. Set `inverted` on such a check and the meaning of the result flips:
**condition met = down**. A succeeding check is reported down, a failing one
is reported up, and notifications and incidents follow the flipped verdict.

| Raw status | Stored status | Why |
|---|---|---|
| `up` | `down` | The condition (the thing that should be wrong) was met. |
| `down` | `up` | Condition not met — healthy. |
| `timeout` | `up` | A firewalled or unreachable target usually times out, so a timeout means the condition is not met. |
| `warning` | `down` | A warning counts as up today, so it flips with it. |
| `error` | `error` | A broken probe must never look healthy. |

Lifecycle statuses (`created`, `running`, `degraded`) are unchanged.

An inverted check that reports down fails with the sentence **"Expected the
check to fail, but it succeeded"**; the original probe detail stays available
on the result (`original_error` / `original_message`, and `original_status`
carries the raw verdict). The dashboard marks inverted checks with an
**Inverted** badge on the checks list, the split view and the detail page.

It works on every check type, including the passive ones. For a heartbeat or
email reception check the received signal is the condition, so an inverted
heartbeat alerts when a beat arrives and a missed one counts as healthy.

The option is available on the create form under a dedicated **Invert result**
section (deep-linkable with `?section=inverted`), as `inverted` on the
[API](/api) and in [config as code](./config-as-code.md), and on import from
Uptime Kuma as the monitor's *upside-down* mode. Toggling it on an existing
check applies from the next result — history and incidents are not rewritten.
The [`POST checks/test-run`](/api) response always shows the raw, non-inverted
verdict, regardless of the setting.

## Check Intervals

Supported interval formats:

- Seconds: `10s`, `30s`, `60s`
- Minutes: `1m`, `5m`, `15m`
- Hours: `1h`, `6h`, `24h`, `168h` (1 week), `336h` (2 weeks), `720h` (30 days)

The dashboard's interval picker offers 1 week / 2 weeks / 30 days for any
check type whose `MaxPeriod` allows it (uncapped by default — see the table
below), useful for slow-moving checks like domain expiration. Every region
you select still runs the check at the full interval — see
[Multiple regions](#multiple-regions).

### Minimum intervals

The API enforces a minimum period per check type — both in the dashboard and
on direct API calls (`400 VALIDATION_ERROR` naming the floor):

| Check type | Minimum period | Default period |
|------------|----------------|----------------|
| `browser` | `60s` | `5m` |
| `js` | `30s` | `1m` |
| `ssl` | `1h` | `6h` |
| `domain` | `6h` | `24h` |
| `dnsbl` | `15m` | `1h` |
| `crawl` | `1h` | `24h` |
| All other types | `10s` | `1m` |

Heavy check types (headless browser, custom scripts) carry higher floors
because each run can occupy a monitoring slot for several seconds — a fast
period would keep a runner busy full-time. Existing checks are grandfathered:
a period created before a floor was raised keeps working, and the limit
applies on the next edit. The check detail page shows a warning when a check
occupies 50% or more of a runner slot (its *duty cycle*).

Recommended minimum: `30s` for production.

### Multiple regions

The `period` applies **per region**: each region you select runs the check at
the full interval, and SolidPing staggers the regions across the period so they
don't all fire at once. A `60s` check on 3 regions runs every 60 seconds *in
each region* (roughly 20 seconds apart), for a combined detection interval of
about 20 seconds — selecting more regions multiplies coverage, it does not
divide the frequency.

By default the inter-region offset ("spread") is `period ÷ region count`. Set
`regionSpread` (a duration, API-first) to override it — e.g. `1s` to sample all
regions almost simultaneously for comparative cross-region latency, or `0s` to
fire them together. It must satisfy `0 ≤ regionSpread < period`.

Because every region executes independently, a multi-region check consumes
`regions × 60s ÷ period` checks per minute against your plan's
**checks-per-minute** limit (a `60s` check on 3 regions counts as 3/min). The
**Usage** page reflects this multiplier.

## Best Practices

1. **Use appropriate timeouts** - Set timeouts based on expected response times
2. **Avoid excessive frequency** - Sub-minute checks increase load on both SolidPing and targets
3. **Use meaningful names** - Make check names descriptive for quick identification
4. **Set appropriate thresholds** - Balance between noise and missing real issues
5. **Monitor from multiple regions** - Use distributed workers for global services
6. **Use database checks for actual connectivity** - Prefer native database checks (PostgreSQL, MySQL, Redis) over generic TCP checks for database monitoring
7. **Leverage heartbeat checks** - Use heartbeat mode for monitoring cron jobs and batch processes
