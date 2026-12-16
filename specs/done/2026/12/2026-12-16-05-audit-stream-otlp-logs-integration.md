---
model: fable
effort: high
---

# Audit events cannot be sent as OpenTelemetry logs: an "OTLP logs" integration per organization

GitHub Issue: https://github.com/fclairamb/solidping/issues/1431

Part 4 of six (see the table in `2026-12-16-02-audit-stream-engine-and-webhook.md`).
**Implement parts 1 and 2 first**: this spec adds a sink to the engine of part 1 and reuses
the dashboard panel and status card of part 2. Independent of parts 3 and 5.

## Source

Issue #1431, § OTLP logs: "OTLP/HTTP logs is the most useful second sink: Grafana (Loki),
Datadog, Elastic, Splunk, Honeycomb and every OpenTelemetry Collector accept it". Per
organization (hosted): "an 'OpenTelemetry (OTLP logs)' integration type next to the webhook:
endpoint URL, headers (for example the vendor API key, stored sealed), same category filters
and the same outbox and retry delivery as the webhook."

The server-wide variant of the same section (through `SP_OTEL_ENABLED`) is part 6.

## Problem

- A webhook needs a receiver that speaks SolidPing's envelope. Most log platforms do not
  take an arbitrary JSON POST, but all of them take OTLP/HTTP logs, directly or through an
  OpenTelemetry Collector.
- Every integration type today is a notification channel or a data source
  (`models.CapabilitiesFor`, `server/internal/db/models/integration.go:129`). Its `default`
  branch answers `CanNotify: true`: a new type that is not listed explicitly would be offered
  as an incident channel.
- The OpenTelemetry SDK already in the binary (`server/internal/otelsetup`) cannot be the
  sender here. Its batch processor exports in the background and drops on failure, per
  process: it has no cursor, no per-organization endpoint and no way to tell the engine
  which record was refused.

## Why a spec

A new connection type (model, validation, sealing, policy, OpenAPI, dashboard, docs), a wire
mapping that becomes a contract for customers' queries and alerts, and a new direct
dependency (`go.opentelemetry.io/proto/otlp`, today indirect in `server/go.mod`).

## Proposal

### 1. Connection type `otlp-logs`

`models.ConnectionTypeOTLPLogs ConnectionType = "otlp-logs"`. UI name "OpenTelemetry (OTLP
logs)".

Register it everywhere a type is listed, and check each with its existing guard test:

- `AllConnectionTypes` and an **explicit** case in `CapabilitiesFor`:
  `Capabilities{CanStreamAudit: true}`, `CanNotify: false`. Consequences to verify, not to
  re-implement: `notifications.GetSender` has no sender for it, `POST /:uid/test` answers
  `ErrIntegrationNotNotifiable`, `checkchannels` refuses to bind it to a check, and it never
  appears in a severity.
- `validConnectionTypes`, and `senderURLSettingsKey` with `url`
  (`server/internal/handlers/integrations/service.go:627`, `:795`), so the URL goes through
  `ValidateSenderURL` and the egress guard when the integration is saved.
- `credentials.ConnectionSecretFields`: `secretHeaders`, with the same rules as the webhook
  (part 1 §9: names returned in `secretHeaderNames`, an empty value keeps the stored one).
- The operator policy (`integrations.enabled` / `integrations.disabled`) applies by type name
  with no code change: confirm with a test.
- `settings_drift_test.go` (the form's keys against the sink's settings struct), the OpenAPI
  enum, `wiki/api-specification/integrations.md`, `wiki/database-model/notifications.md`.
- `sp apply` accepts the type in `channels` (it goes through the same validation).

An integration of this type exists only to stream. Creating one without an `auditStream`
object enables the stream with the default categories; `auditStream.enabled: false` creates
it off. `isDefault` is refused (`400`) for a type that cannot notify.

Settings (a struct with JSON tags, as the other senders have):

| Key | Required | Meaning |
|---|---|---|
| `url` | yes | The logs endpoint, used as is, `http` or `https`. It usually ends with `/v1/logs`. No path is appended |
| `headers` | no | Plain request headers |
| `secretHeaders` | no | Sealed request headers (the vendor API key) |
| `compression` | no | `gzip` (default) or `none` |
| `serviceName` | no | The `service.name` resource attribute. Default `solidping-audit` |

`Content-Type`, `Content-Encoding`, `Content-Length` and `User-Agent` cannot be set through
`headers` or `secretHeaders`.

### 2. Sink

`auditstream` sink for the type, in `server/internal/auditstream/otlp` (or next to the
webhook sink, the implementer chooses, but the mapping lives in one function that part 6
reuses):

- OTLP/HTTP, binary protobuf (`Content-Type: application/x-protobuf`), one
  `ExportLogsServiceRequest` per batch, built from `go.opentelemetry.io/proto/otlp`
  (`collector/logs/v1`, `logs/v1`, `common/v1`, `resource/v1`). gRPC and the JSON encoding
  are not offered.
- `MaxBatch()` is 100. After a failure the engine offers one event (part 1 §4), which pins a
  record a receiver refuses.
- Sent with `httpclientpool.NewGuardedClient` (30 s timeout), the URL re-validated at each
  attempt, `User-Agent` as the webhook.
- Outcome:
  - `2xx` and no rejection: every record accepted.
  - `2xx` with `partial_success.rejected_log_records > 0`: nothing accepted, error
    "the receiver rejected N of M records: <error_message>". OTLP does not say which records
    were refused, so the batch is re-sent one record at a time and the refused one stops the
    stream until an admin fixes the receiver or uses Skip. Records sent twice carry the same
    `solidping.event.uid`.
  - `2xx` with `rejected_log_records == 0` and a message: accepted, the message logged at
    debug.
  - A `2xx` body that does not decode as `ExportLogsServiceResponse` (many gateways answer
    empty or JSON): accepted.
  - Anything else, a transport error or a timeout: nothing accepted. `Retry-After` is
    honored through `jobdef.ParseRetryAfter`.
- `last_error` keeps the status and the capped response body, never a header.

### 3. Mapping (a contract: document it, test it with a golden file)

Resource: `service.name` = `serviceName`, `service.version` = the server version.
Scope: name `solidping.audit`, version = the server version.

One `LogRecord` per event:

| Field | Value |
|---|---|
| `time_unix_nano` | the event's `createdAt` |
| `observed_time_unix_nano` | the time of the attempt |
| `event_name` | `solidping.audit.` + the event type, for example `solidping.audit.member.role_changed` |
| `severity_number` / `severity_text` | `WARN` (13) for the types below, `INFO` (9) otherwise |
| `body` | a string: the wire event of part 1 §3 as compact JSON, byte for byte what the webhook sends in `data` |

Attributes (omitted when the event has no value for them):

| Attribute | From |
|---|---|
| `solidping.event.uid`, `solidping.event.type`, `solidping.event.category` | `uid`, `eventType`, `category` |
| `solidping.organization.uid`, `solidping.organization.slug` | `organization` |
| `solidping.actor.type` | `actorType` |
| `user.id`, `user.full_name`, `user.email` | `actorUid`, `actorName`, `actorEmail` |
| `client.address`, `user_agent.original` | `sourceIp`, `userAgent` |
| `solidping.target.type`, `solidping.target.uid`, `solidping.target.name` | `payload.target_*` |
| `solidping.changed_fields` | `payload.changed_fields` (string array) |
| `solidping.incident.uid`, `solidping.check.uid` | `incidentUid`, `checkUid` |
| `solidping.login_failed.count` | `payload.count` of an `auth.login_failed` |

Check the `user.*`, `client.*` and `user_agent.*` names against the semantic conventions
version the repo pins (`semconv` import in `server/internal/otelsetup/otelsetup.go`) and use
its constants.

Severity, defined once as `auditstream.Severity(eventType)` and shared with the syslog sink
(part 5; whichever part lands first creates it): **warning** for `auth.login_failed`,
`auth.token_misuse`, `integration.audit_stream.disabled`, `integration.audit_stream.skipped`
and `integration.audit_stream.failing`; **notice** for everything else. OTLP has no
"notice": it maps to `INFO`.

A failed sign-in follow-up (part 1 §6) is a second record with the same
`solidping.event.uid` and a higher `solidping.login_failed.count`.

### 4. Dashboard

Reuse the design reference primitives and the components of part 2. All seven locales.

- `ConnectionType` in `web/dash0/src/api/hooks.ts`, a label in
  `web/dash0/src/lib/channel-labels.ts`, an icon in
  `web/dash0/src/components/integrations/integration-icon.tsx`.
- `web/dash0/src/routes/orgs/$org/integrations.new.tsx`: a third group **"Audit log
  destinations"** (`data-testid="group-audit"`) after "Notification channels" and "Data
  sources", holding this type (and `syslog` when part 5 lands). The page explains in one
  line that a webhook can receive audit events too.
- Form panel (`integration-form.tsx`): endpoint URL with the hint "Usually ends with
  /v1/logs", the header editor of part 2 §3, compression, service name under "Advanced", then
  the "Audit events" panel of part 2 §2 with the switch on by default.
- The integration page shows the status card of part 2 §4 and "Send a test event". The
  incident "Send test" button is not rendered for a type that cannot notify.
- Notification pickers (severities, check channels, escalation steps) must not list the
  type: verify each picker, and fix the ones that build their list from all integrations.

### 5. Docs

`web/docs/docs/features/audit-log.md` § Streaming to a SIEM: a subsection **"OpenTelemetry
(OTLP logs)"** with the settings, the mapping tables above, the severity rule, deduplication
on `solidping.event.uid`, and two worked examples, each verified against the current
documentation of the product before it is written:

- an OpenTelemetry Collector (`otlp` receiver with the `http` protocol, a `file` or `debug`
  exporter) and the URL to enter;
- one hosted backend that takes OTLP/HTTP with an API key header, with the header to add as a
  secret header and a query that lists the audit events.

State the version ("Since vX.Y"). Refresh the French translation. Add the type to the
integrations list of `web/docs/docs/configuration/notifications.md` only as a pointer to the
audit log page: it is not a notification channel.

## Out of scope

- OTLP/gRPC, the JSON encoding, traces and metrics.
- Sending application logs or incidents as OTLP.
- The server-wide OTLP stream (part 6).

## Tests

- Mapping: golden protobuf (decoded to text) for a `member.role_changed`, an
  `auth.login_failed` with a count, a system event with no actor and no IP, and an event
  with `audit.capture_ip` off. A field added to the wire event without a mapping decision
  fails a test.
- Sink against `httptest`: protobuf decodes; gzip on and off; plain and secret headers
  applied, reserved headers refused; `partial_success` with rejections accepts nothing and
  the next attempt sends one record; empty and JSON `2xx` bodies accepted; `503` with
  `Retry-After`; the egress guard refuses a private address when it enforces.
- Service: create with defaults enables the stream; `isDefault` refused; the type cannot be
  bound to a check or a severity; operator policy forbids it; `secretHeaders` never returned;
  `sp apply` round-trip.
- `slowtests` (Docker, `make test-slow`): a real OpenTelemetry Collector container receives
  a batch and writes it with a file exporter; the test reads the event uid back.
- Playwright: create the integration from the "Audit log destinations" group against a local
  HTTP receiver, an invitation produces a POST with `Content-Type: application/x-protobuf` on
  the configured path, the status card shows Delivering; the type is absent from a severity
  picker (positive control: a webhook integration is present there).
- Locale parity tests, `make lint`, `make test`.

## Resolved open questions

Every question below is settled by its recommended answer, which the implementation follows (autopilot: recommended answer).

1. **Full URL or base URL?** Recommended: the full logs URL, used as is, like
   `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT`. Hosted backends use paths such as `/otlp/v1/logs`, and
   appending a path to a base silently breaks them.
2. **Body as a JSON string or as a structured map?** Recommended: a JSON string. Every
   backend stores a string body as the log line; a map body is flattened differently by each
   of them. The indexed fields are attributes anyway.
3. **`event_name` prefix.** Recommended: `solidping.audit.<eventType>`. One field separates
   audit records from any other log of the same pipeline, with no deprecated `event.domain`
   attribute.
4. **Default `service.name`.** Recommended: `solidping-audit`, not `solidping`, so audit
   records do not mix with the server's own logs in backends that index by service (it is
   the stream label in Loki).

## Closing the issue

This spec does not close #1431 by itself: the last delivered part does. The implementing PR
body references it as `Part of #1431`.
