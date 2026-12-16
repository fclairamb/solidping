---
model: fable
effort: high
---

# Audit events cannot reach an on-prem SIEM: a "Syslog" integration over TCP and TLS

GitHub Issue: https://github.com/fclairamb/solidping/issues/1431

Part 5 of six (see the table in `2026-12-16-02-audit-stream-engine-and-webhook.md`).
**Implement parts 1 and 2 first**: this spec adds a sink to the engine of part 1 and reuses
the dashboard panel and status card of part 2. Independent of parts 3 and 4. If part 4 is
already merged, the "Audit log destinations" group, the non-notifying type plumbing and
`auditstream.Severity` exist: reuse them. If not, this spec creates them as described there
(part 4 §1, §3 and §4).

## Source

Issue #1431, § Syslog over TCP: "For on-prem SIEMs and log stacks (Wazuh, Graylog,
rsyslog/syslog-ng, QRadar, ArcSight)":

- "A 'Syslog' integration type: host, port, transport **TCP** or **TCP + TLS** (RFC 5425,
  with optional custom CA and client certificate), RFC 5424 framing (octet counting, RFC
  6587), configurable facility and app-name."
- "Message body: the same JSON event as the webhook payload. Severity is mapped from the
  category, for example failed sign-ins and token misuse → `warning`, the rest → `notice`."
- "Same category filters, outbox and retry delivery as the other sinks. A persistent
  connection with reconnect and backoff."
- "Plain UDP is not offered, because it gives no delivery guarantee."

The server-wide equivalent configured by environment variables is part 6.

## Problem

On-prem SIEMs and log stacks ingest syslog. They do not expose an HTTP collector to the
internet and often cannot verify a webhook signature. Nothing in SolidPing speaks syslog.

Two facts shape the design:

- **Syslog over TCP has no application acknowledgment.** A write that succeeds says the
  bytes reached the local kernel, not that the receiver stored them. The webhook and OTLP
  sinks get a status code per request; this one does not.
- The destination is a host and a port, not a URL, so the HTTP client guard does not apply.
  The existing non-HTTP sender shows the pattern: `dialMQTTBroker`
  (`server/internal/notifications/mqtt.go:253`) dials through `guard.DialContext` and wraps
  the connection in TLS itself, and `checkSenderHost`
  (`server/internal/notifications/urlvalidate.go:63`) validates the host at save time.

## Why a spec

A new connection type, a wire format defined by three RFCs, a connection that outlives a job
run, TLS with customer-supplied certificates and a sealed private key, and a delivery
guarantee that must be stated honestly.

## Proposal

### 1. Connection type `syslog`

`models.ConnectionTypeSyslog ConnectionType = "syslog"`. UI name "Syslog (TCP / TLS)".
Registered like `otlp-logs` in part 4 §1: explicit `CapabilitiesFor` case with
`CanStreamAudit` only, `AllConnectionTypes`, `validConnectionTypes`, the secret registry,
the OpenAPI enum, the wiki pages, the operator policy by name, `sp apply`. Creating one
enables the stream with the default categories unless `auditStream.enabled` is false.
`isDefault` is refused.

Settings:

| Key | Required | Default | Meaning |
|---|---|---|---|
| `host` | yes | | Host name or IP of the receiver |
| `port` | no | `6514` with TLS, `514` without | 1 to 65535 |
| `transport` | no | `tls` | `tls` (RFC 5425) or `tcp` (plain, RFC 6587) |
| `caCertificate` | no | system roots | PEM. When set, it replaces the system roots for this connection |
| `clientCertificate` | no | | PEM, for mutual TLS |
| `clientKey` | with `clientCertificate` | | PEM private key. **Secret**: sealed at rest, never returned |
| `serverName` | no | `host` | Name verified in the receiver's certificate |
| `framing` | no | `octet-counting` | `octet-counting` (RFC 6587 §3.4.1, the only framing RFC 5425 allows) or `newline` (non-transparent framing, LF) |
| `facility` | no | `logaudit` | A facility name (`kern`, `user`, `auth`, `authpriv`, `logaudit`, `local0` to `local7`...) or its number 0 to 23 |
| `appName` | no | `solidping` | APP-NAME, 1 to 48 printable ASCII characters, no space |
| `hostname` | no | host of `server.base_url` | HOSTNAME, at most 255 printable ASCII characters |

Validation at save (`400 VALIDATION_ERROR`, each with the field named):

- `host` passes `checkSenderHost` with the egress guard (exported or moved as needed).
- `transport: tcp` with any TLS field set is refused.
- Certificates parse as PEM, the key matches the certificate, `clientKey` without
  `clientCertificate` (and the reverse) is refused. An expired certificate is refused, with
  its expiry date in the message.
- There is no "skip certificate verification" setting. A self-signed receiver is handled
  with `caCertificate`.
- UDP is not offered. An unknown `transport` is refused.

`credentials.ConnectionSecretFields`: `clientKey`.

### 2. Message

RFC 5424, one message per event:

```
<109>1 2026-12-16T09:12:44.512000Z solidping.acme.com solidping - member.role_changed - {"uid":"0b0c6f8e-...","eventType":"member.role_changed",...}
```

| Part | Value |
|---|---|
| PRI | `facility * 8 + severity`. Severity 4 (warning) or 5 (notice) from `auditstream.Severity` (part 4 §3): warning for `auth.login_failed`, `auth.token_misuse` and the stream's own `disabled`, `skipped`, `failing` events; notice otherwise. `<109>` is `logaudit` (13) and notice (5) |
| VERSION | `1` |
| TIMESTAMP | The event's `createdAt`, UTC, RFC 3339 with six fractional digits |
| HOSTNAME | `hostname` setting |
| APP-NAME | `appName` setting |
| PROCID | `-` |
| MSGID | The event type, cut at 32 characters (`org.two_factor_requirement.disabled` is 35). The full type is in the JSON |
| STRUCTURED-DATA | `-`. A custom SD-ID needs a private enterprise number, which the project does not have |
| MSG | The wire event of part 1 §3 as compact JSON, UTF-8, no BOM, byte for byte what the webhook sends in `data`. Compact JSON contains no raw line feed, so `newline` framing is safe |

Framing: `octet-counting` writes `<length> <message>` with the length in bytes;
`newline` writes `<message>\n`.

Size: an event is typically under 2 KB but is not bounded by 2048 bytes, the minimum RFC
5425 receivers must accept. The message is never cut (cut JSON is worse than a long line).
If one exceeds 32 KiB, its `payload` is replaced by `{"truncated": true}` and the rest of
the event is kept, so the receiver still has the `uid` to read it through the API. The docs
tell operators to raise the receiver's maximum message size.

A failed sign-in follow-up (part 1 §6) is a second message with the same `uid` and a higher
`payload.count`.

### 3. Connection and delivery

Sink in `server/internal/auditstream/syslog` (or the place part 4 chose for sinks).

- **Dial** through the egress guard (`guard.DialContext`, 10 s timeout), then
  `tls.Client` for `tls`: minimum TLS 1.2, `RootCAs` from `caCertificate` or the system
  pool, `ServerName`, the client certificate when set.
- **Persistent connection**: one connection per stream per server process, kept in the sink
  between job runs, closed after 5 minutes idle and at shutdown. A delivery job that runs on
  another replica opens its own. The engine's lease guarantees one writer per stream at a
  time.
- `MaxBatch()` is 100. For each batch:
  1. Reuse the connection, or dial.
  2. Write the frames with a 10 s write deadline. A write error closes the connection.
     After a write timeout the connection is always closed (a `tls.Conn` cannot be written
     to again after one).
  3. **Liveness probe**: read with a 200 ms deadline. A syslog receiver sends nothing, so a
     timeout means the connection is still open: the batch is accepted. End of file, a
     reset or any data error means the peer closed: nothing of the batch is accepted, the
     connection is closed, and the engine re-sends the batch after its backoff. A read
     timeout on a `tls.Conn` is recoverable (verify it with a test against the Go version
     of `server/go.mod`).
  4. A batch that failed on a reused connection is retried once, immediately, on a fresh
     connection before it counts as a failed attempt: an idle connection dropped by a
     firewall must not cost a 30 s backoff.
- **Reconnect and backoff** are the engine's (part 1 §4): 30 s to 1 h, for ever, cursor
  kept. Nothing is dropped while the receiver is down.
- `last_error` holds the dial, TLS or write error (for example "x509: certificate signed by
  unknown authority"), never key material.
- `POST .../audit-stream/test` dials a fresh connection, sends the synthetic test event,
  runs the probe and closes: it proves host, port, TLS and framing.

**What is guaranteed, to be written in the docs as such**: ordered delivery, nothing lost
while the receiver is unreachable, and a batch re-sent when the connection was found closed
(so duplicates are possible: deduplicate on `uid`). Not guaranteed: a message written just
before the receiver crashes can be lost without SolidPing knowing, because syslog has no
acknowledgment. Organizations that need an acknowledged delivery use the webhook or OTLP.

### 4. Dashboard

In the "Audit log destinations" group of `integrations.new.tsx`. Form panel, all seven
locales, usable on a phone:

- Host, port (placeholder follows the transport), transport (`TLS`, `TCP without
  encryption` with a warning line that events then cross the network in clear).
- When TLS: CA certificate (textarea, PEM), client certificate (textarea), client key
  (secret textarea: a placeholder pill once stored, never the value), server name under
  "Advanced".
- "Advanced": framing, facility (select), app name, hostname.
- Then the "Audit events" panel and, on the integration page, the status card and "Send a
  test event" of part 2.
- A preview of one message, built client side from the settings, so the admin sees the line
  the SIEM will get.

### 5. Docs

`web/docs/docs/features/audit-log.md` § Streaming to a SIEM: a subsection **"Syslog (TCP /
TLS)"**: the settings, the message table and an example line, the severity rule, the
framing choice, the size note, the delivery guarantee paragraph above in plain words, and
two receiver examples, each verified against the product's current documentation before it
is written:

- rsyslog: an `imtcp` input with TLS and octet-counted framing, writing the JSON to a file;
- one SIEM from the issue's list that takes syslog over TCP (pick the one whose TCP input
  and JSON decoding are documented most precisely), with the decoder or rule that reads the
  JSON message.

"Since vX.Y". Refresh the French translation.

## Out of scope

- UDP, RELP, RFC 3164 (BSD) format, CEF and LEEF bodies, the `@cee:` cookie. Add on request.
- The server-wide stream configured by environment variables (part 6).

## Tests

- Formatter (pure, table-driven): PRI for each severity and several facilities; timestamp
  format; MSGID cut at 32; app name and hostname validation; both framings; a 40 KiB event
  becomes a `truncated` payload with its uid; non-ASCII names survive as UTF-8.
- Sink against an in-process listener that parses the frames:
  - plain TCP and TLS with a test CA; mutual TLS (a listener that requires a client
    certificate); a wrong CA fails with the x509 error in `last_error`; wrong `serverName`
    fails;
  - the connection is reused across two batches (one accept on the listener);
  - the listener closes after the first batch: the second batch is detected by the probe or
    the write, retried once on a fresh connection, and every event arrives at least once and
    in order (positive control: without the close, exactly once);
  - the listener is down: the attempt fails, the cursor does not move, and delivery resumes
    when it is back;
  - the egress guard refuses a private address when it enforces.
- Service: validation table (each rule of §1), `clientKey` sealed and never returned,
  stream enabled by default on create, the type absent from notification pickers.
- `slowtests` (Docker): a real rsyslog (or syslog-ng) container with a TCP input writes
  what it receives to a file; the test reads the event uid back from it.
- Playwright: create the integration against a local TCP listener started by the spec, an
  invitation produces a line whose JSON has `eventType: "member.invited"`; the listener
  stops, the status card shows Failing; it restarts, **Retry now**, the waiting events
  arrive.
- Locale parity tests, `make lint`, `make test`.

## Resolved open questions

Every question below is settled by its recommended answer, which the implementation follows (autopilot: recommended answer).

1. **Default transport.** Recommended: TLS. Plain TCP stays available because many
   collectors inside a private network have no certificate, but it is a choice the admin
   makes with a warning in front of them.
2. **Offer `newline` framing?** Recommended: yes, as an option. The issue asks for octet
   counting, which is the default and the only framing RFC 5425 allows, but several TCP
   inputs expect one message per line.
3. **Default facility.** Recommended: `logaudit` (13), the facility RFC 5424 reserves for
   audit logs.
4. **A setting to skip certificate verification?** Recommended: no. A custom CA covers
   self-signed receivers, and an audit stream sent to an unverified peer defeats its purpose.

## Closing the issue

This spec does not close #1431 by itself: the last delivered part does. The implementing PR
body references it as `Part of #1431`.
