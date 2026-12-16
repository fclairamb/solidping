---
model: fable
effort: high
---

# A self-hosted operator cannot ship every organization's audit events to one collector

GitHub Issue: https://github.com/fclairamb/solidping/issues/1431

Part 6 of six (see the table in `2026-12-16-02-audit-stream-engine-and-webhook.md`).
**Implement parts 1, 4 and 5 first**: this spec runs the engine of part 1 for the whole
server, with the OTLP mapping of part 4 and the syslog sink of part 5. Part 3 gives it the
notice schedule; without part 3 the notice of §5 is left out and said so in the PR.

## Source

Issue #1431:

- § OTLP logs, "Self-hosted, server-wide (cheap first step): when `SP_OTEL_ENABLED` exports
  logs, also emit each audit event as an OTLP log record (`event.name` = audit type,
  attributes for org, actor, target, changed fields, IP). Filtering on
  `event.domain=solidping.audit` (or similar) separates audit from application logs. This
  reuses the existing pipeline and needs no new UI. Gate it behind its own toggle so
  operators opt in."
- § Syslog over TCP, "Self-hosted: a server-wide equivalent configured by env vars, so an
  operator can ship every org's audit events to one collector."

## Problem

- After parts 1 to 5 a stream belongs to one organization and is set up by its admin. A
  self-hosted operator with thirty organizations must create thirty integrations, and a new
  organization streams nothing until someone remembers.
- The server already exports to an OpenTelemetry collector (`server/internal/otelsetup`,
  `SP_OTEL_*`). Audit events are not in that flow: they are rows of `events`, not log lines.
  Only the slog bridge feeds the logger provider (`server/main.go:288`), and the provider
  exists only when application logs are exported (`cfg.OTel.Logs`,
  `otelsetup.go:72`).
- The engine reads one organization at a time: `models.ListEventsFilter.OrganizationUID` is
  required. `audit_streams.organization_uid`, `integration_uid` and `system_sink` were made
  ready for this in part 1 §2.

## Why a spec

New configuration keys and environment variables (with the koanf multi-word quirk), a
cross-organization read of the trail, a second logger provider, operator-facing status and
notices, and a decision on what "reuse the existing pipeline" guarantees.

## Proposal

### 1. System streams

A **system stream** is a row of `audit_streams` with `system_sink` set (`otlp` or `syslog`)
and no organization or integration. It is configuration-driven: at startup (in the startup
job, next to the other `ensure*` steps) each sink's configuration is reconciled with its
row.

- Turned on for the first time: the row is created with `cursor_at = now`. No backfill.
- Still on at the next start: the cursor is kept, so a restart or an upgrade loses nothing
  and delivery resumes where it stopped.
- Turned off: the row is disabled. Turned on again later: it starts from that moment.
- Categories from the sink's configuration (below), validated at startup: an unknown
  category is a configuration error that stops the boot with a message naming it.

Engine changes (`server/internal/auditstream`, part 1 §4):

- A cross-organization forward read: a DB method beside `ListEvents`, both engines, ordered
  by `(created_at, uid)`, with the same settle window and category filter and no
  organization predicate. It uses `idx_events_created`; add an index only if the query plan
  on Postgres needs one (check with `explain` on a table of a few million rows, and say what
  was measured in the PR).
- The wire event's `organization` (`uid`, `slug`) is resolved per event, with a small cache.
- The "never streamed" exclusions and the failed sign-in follow-ups (part 1 §5, §6) apply
  unchanged.
- The "last word" rule and the `integration.audit_stream.*` events do not apply: there is no
  integration and no organization to scope an event to. Turning a system stream on or off is
  an operator action on the host, logged at `WARN` with the sink and the categories.
- A cursor older than the retention horizon (events deleted before delivery) is moved to the
  horizon with a `WARN` log and the notice of §5.
- The sweep treats a system stream like any other: due, lease, one delivery job
  (organization-less, like the periodic jobs).

Per-organization streams are unaffected and can coexist: an event may then reach both an
organization's SIEM and the operator's collector.

### 2. OTLP logs through the server's OpenTelemetry configuration

Configuration (`config.OTelConfig` gains a nested `Audit` struct, so the environment names
map without a manual reader):

| Key | Env | Default | Effect |
|---|---|---|---|
| `otel.audit.enabled` | `SP_OTEL_AUDIT_ENABLED` | `false` | Sends audit events as OTLP log records. Needs `SP_OTEL_ENABLED=true`; set without it, the boot stops with an error that says so |
| `otel.audit.categories` | `SP_OTEL_AUDIT_CATEGORIES` | the default set of part 1 §5 | Comma-separated categories |

It is independent of `SP_OTEL_LOGS`: an operator can export audit events without the
application logs, and the reverse.

Sending:

- `otelsetup.Provider` builds a **second** `LoggerProvider` for audit when
  `otel.audit.enabled` is on: same endpoint, protocol (`http` or `grpc`) and `insecure`
  setting as the rest of `SP_OTEL_*`, its own exporter and batch processor, the same
  resource (`service.name = solidping`). It is never attached to slog. The slog bridge of
  `main.go` stays conditioned on `SP_OTEL_LOGS` only: today `Start` returns the provider and
  `main.go` bridges whenever it is non-nil, so the two must be separated.
- The sink converts each wire event with the mapping of part 4 §3 and emits it through a
  logger whose scope name is `solidping.audit`: `event_name =
  solidping.audit.<eventType>`, the same severity, body and attributes. The mapping function
  must produce one neutral description (name, time, severity, body, attributes) that both
  the protobuf builder of part 4 and this emitter consume, so the two cannot drift. A test
  compares them attribute by attribute.
- Operators separate audit records from application logs with the `event_name` prefix or the
  scope name. This replaces the issue's `event.domain` attribute, which the semantic
  conventions deprecated.
- **Delivery**: after emitting a batch the sink calls `ForceFlush` on the audit provider and
  the batch is accepted only if it returns no error. The cursor then moves. So a collector
  outage keeps the cursor in place and the engine retries with its backoff, like every other
  sink. This must be proven by a test (collector down: cursor does not move; collector back:
  every event arrives). If the pinned SDK version does not return the export error from
  `ForceFlush`, do not ship a best-effort stream silently: write the finding in the PR, and
  for `protocol: http` send with the protobuf sink of part 4 against the configured
  endpoint (`/v1/logs`), refusing `otel.audit.enabled` with `protocol: grpc` at boot with a
  clear message.

### 3. Syslog through environment variables

Configuration `audit.syslog.*`. Every multi-word key is unreachable by koanf's env loader:
bind them by hand in `applyAuditEnv` and list them in `manualReaderEnvVars`
(`server/internal/config/config.go:3792`, `envvars.go:92`), like the existing `SP_AUDIT_*`.

| Env | Default | Effect |
|---|---|---|
| `SP_AUDIT_SYSLOG_HOST` | unset | The receiver. Setting it turns the stream on |
| `SP_AUDIT_SYSLOG_PORT` | `6514` with TLS, `514` without | |
| `SP_AUDIT_SYSLOG_TRANSPORT` | `tls` | `tls` or `tcp` |
| `SP_AUDIT_SYSLOG_CA_FILE` | system roots | PEM file |
| `SP_AUDIT_SYSLOG_CLIENT_CERT_FILE`, `SP_AUDIT_SYSLOG_CLIENT_KEY_FILE` | unset | PEM files, for mutual TLS |
| `SP_AUDIT_SYSLOG_SERVER_NAME` | the host | Name verified in the certificate |
| `SP_AUDIT_SYSLOG_FRAMING` | `octet-counting` | or `newline` |
| `SP_AUDIT_SYSLOG_FACILITY` | `logaudit` | |
| `SP_AUDIT_SYSLOG_APP_NAME` | `solidping` | |
| `SP_AUDIT_SYSLOG_HOSTNAME` | host of `server.base_url` | |
| `SP_AUDIT_SYSLOG_CATEGORIES` | the default set of part 1 §5 | Comma-separated |

- Same validation as the integration (part 5 §1), run at startup: an invalid value stops the
  boot with the variable named. Certificates are files, not values, so they come from a
  mounted secret and never appear in the environment. They are re-read at each dial, so a
  renewed certificate needs no restart.
- The sink is part 5's, with the same message, framing, persistent connection, liveness
  probe and guarantee. The JSON carries `organization`, which is how the collector tells the
  organizations apart.
- The destination is operator configuration, like the SMTP server and the OTLP endpoint: it
  is dialed directly, not through the egress guard, so a collector on a private network
  works without `allow private` being opened to every organization.

### 4. Status for the operator

"No new UI" in the issue means no setup form: the configuration is the environment. But a
stream nobody can see is the failure mode this whole issue exists to remove.

- `GET /api/v1/system/audit-streams` (super admin, `RequireSuperAdmin`): the system streams
  with the `status` object of part 1 §10 (`state`, `lastEventAt`, `pendingCount`,
  `lastError`...), the sink and the categories. No secret, no file path content.
- `POST /api/v1/system/audit-streams/:sink/retry` (super admin): `next_attempt_at = now`.
  There is no skip: an operator who wants to drop a backlog turns the stream off and on.
- A read-only "Audit streams" tab in the server section of dash0
  (`web/dash0/src/routes/orgs/$org/server.*.tsx`), listing each configured system stream
  with the status card of part 2 §4 (no test, no skip, **Retry now** when failing) and, when
  none is configured, two lines pointing to the docs. All seven locales.
- The Prometheus series of part 1 §4 cover system streams with `sink="system-otlp"` and
  `sink="system-syslog"`.
- `wiki/runbooks/observability-toggles.md` and the root `AGENTS.md` § Observability toggles
  gain `SP_OTEL_AUDIT_ENABLED` (one line each).

### 5. Notice to the operator

With part 3's schedule (1 hour of failures, then 24 hours, then weekly; one recovery
notice), for system streams the recipient is the operator, through `opsnotify`:

- A new event `audit_stream.failing` (`server/internal/opsnotify/notice.go`), added to
  `SubscribableEvents` so an operator subscribes recipients on the server notifications
  page. The string is persisted in the `operator_notifications` parameter: choose it once.
  The recovery notice travels under the same event.
- Subject and body in the style of the watchdog notices: which sink, since when, the last
  error, how many events wait, the retention horizon, a link to the "Audit streams" tab.
- Also sent for a retention gap (events deleted before they could be delivered).
- No recipient subscribed: a `WARN` log at each notice point, so the fact is at least in the
  server's logs.

### 6. Docs

- `web/docs/docs/features/audit-log.md` § Streaming to a SIEM: a subsection **"For the whole
  server (self-hosted)"**: the two sinks, their variables, that it covers every
  organization including future ones, starts at first enable and survives restarts, how to
  tell audit records apart in the OTLP flow, the guarantee of each sink, and how to
  subscribe to the failure notice.
- The configuration reference pages that list `SP_OTEL_*` and `SP_AUDIT_*`
  (`web/docs/docs/configuration/`, `features/observability.md`): the new variables, with
  "Since vX.Y". `server/internal/envcheck/docs_defaults_test.go` compares the defaults
  written in the tables of `web/docs/docs/configuration/*.md` with the code: keep it green.
- A privacy line: it sends member names, emails and, unless `SP_AUDIT_CAPTURE_IP=false`, IP
  addresses of every organization to the operator's collector. Off by default.
- `wiki/api-specification/system.md`, `events-catalogue.md` § Configuration, the OpenAPI
  file. Refresh the French translation of the touched docs pages.

## Out of scope

- A dashboard form to configure server-wide streams. Configuration stays in the environment.
- A server-wide webhook.
- Per-organization opt-out from a server-wide stream.

## Tests

- Reconcile at startup: first enable creates the row at now; a second start keeps the
  cursor; disable then enable restarts from the new time; unknown category, missing
  `SP_OTEL_ENABLED`, bad transport and unreadable certificate file each stop the boot with
  the variable named.
- Engine: events of three organizations arrive in global `(created_at, uid)` order, each
  with its `organization`; the never-streamed types are absent; a failed sign-in follow-up
  works across organizations; a per-organization stream and a system stream on the same
  events advance independently.
- Both DB engines for the cross-organization read (`make test-postgres` in CI).
- OTLP: with a fake OTLP receiver (HTTP and gRPC), the records carry the mapping of part 4;
  `SP_OTEL_LOGS=false` with audit on exports audit records and no application log (positive
  control: with `SP_OTEL_LOGS=true` application logs arrive); receiver down, the cursor does
  not move; receiver back, nothing is missing. The neutral mapping equals the protobuf
  mapping attribute by attribute.
- Syslog: against the in-process listener of part 5, configured by environment; a
  certificate file replaced on disk is used at the next dial.
- API: super admin only (`403` for an org admin), status shape, retry.
- Notice: one `audit_stream.failing` notice at 1 hour to a subscribed recipient, none before,
  recovery notice once; no recipient gives a `WARN` log.
- Playwright: the "Audit streams" tab lists a configured stream and its state for a super
  admin, and is not reachable by an org admin.
- `make lint`, `make test`, and the env-var startup check (`envcheck`) does not flag the new
  names as typos.

## Resolved open questions

Every question below is settled by its recommended answer, which the implementation follows (autopilot: recommended answer).

1. **Run the server-wide OTLP stream through the engine, or emit at write time?**
   Recommended: through the engine. Emitting where the row is inserted would be best
   effort, would run in whichever replica wrote the event, would need a hook in the database
   layer (every row passes through `db.CreateEvent`, several without `audit.Record`), and
   would miss the failed sign-in follow-ups. The engine already exists after part 1.
2. **Does audit export need `SP_OTEL_LOGS`?** Recommended: no. The two are separate
   decisions, and an operator who wants only the audit records should not have to accept
   the application log volume.
3. **Does the server-wide syslog destination go through the egress guard?** Recommended: no.
   It is operator configuration, and the operator's collector is normally on a private
   network.
4. **Where does the failure notice go?** Recommended: a subscribable operator notification
   event. Trade-off: an operator who subscribes nobody only gets a log line and the status
   tab. Sending it to the watchdog recipients instead would reach people without opt-in but
   mixes a logging pipeline fact into platform health.

## Closing the issue

This spec is the last part of #1431. The PR that delivers it carries `Closes #1431` once
parts 1 to 5 are merged; otherwise `Part of #1431`, and the PR of the last remaining part
carries `Closes #1431`. When the last spec is archived to `specs/done/`, verify the issue is
closed and, if the merge did not close it, close it by hand:

    gh issue close 1431 --comment "Implemented by <PRs>; specs: <archived spec paths>"

## Measurement

`EXPLAIN (ANALYZE, BUFFERS)` of the query behind `ListEventsAcrossOrganizations`, on PostgreSQL 17 (throwaway container) with 3M `events` rows over 500 organizations spanning 28 days, the real `events` indexes (001 + 015) in place, ascending keyset cursor, settle window, `org.activation` / `ai.usage` exclusions, `LIMIT 500`.

- Before: with the cursor in the middle of the table (2 weeks behind), the `(created_at > c OR (created_at = c AND uid > u))` predicate gave no index lower bound. Plan: Incremental Sort over `Index Scan using idx_events_created`, `created_at < settled` as the only index condition, 1.46M rows removed by filter, 22.8k buffers read, **279 ms** (244 ms with a category filter). A stream near the head (cursor 1 h old) was fine: Bitmap Heap Scan, **1.2 ms**.
- Fix: the Postgres `ListEvents` adds the redundant bound `created_at >= cursor` next to the OR (same result set). Plan: same Incremental Sort over `idx_events_created`, now range-scanned from the cursor: 501 rows read, 24 buffers, **0.29 ms** (mid cursor), 0.44 ms (mid cursor, `auth.%` category), 0.49 ms (cursor at the oldest event).
- No index added: the existing `idx_events_created (created_at)` serves the stream read; migration 060 is unchanged.
