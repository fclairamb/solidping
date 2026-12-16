---
model: fable
effort: high
---

# Audit events cannot be streamed: a delivery engine with a cursor, and the webhook as first sink

GitHub Issue: https://github.com/fclairamb/solidping/issues/1431

Part 1 of six. This spec builds the delivery engine, its API and the webhook sink. The
others consume it:

| Part | Spec | Content |
|---|---|---|
| 1 | this spec | engine, `audit_streams` table, API, webhook sink |
| 2 | `2026-12-16-03-dash0-audit-stream-webhook.md` | dashboard and docs for the webhook stream |
| 3 | `2026-12-16-04-audit-stream-stalled-notice.md` | notice to admins and operator when a stream stays down |
| 4 | `2026-12-16-05-audit-stream-otlp-logs-integration.md` | per-org OTLP logs integration |
| 5 | `2026-12-16-06-audit-stream-syslog-integration.md` | per-org syslog over TCP/TLS integration |
| 6 | `2026-12-16-07-audit-stream-server-wide.md` | server-wide OTLP and syslog streams for self-hosted |

## Source

Florent filed #1431 (labels `feature`, `iso27001`). Customers working toward ISO 27001
(Annex A 8.15 logging, 8.16 monitoring activities) need the audit trail in their own SIEM,
which keeps the copy, sets the retention and raises the alerts. The issue asks to extend the
existing webhook integration: an "Audit events" option, filterable by category, the same
event shape as `GET /events` with the event `uid`, the same Standard Webhooks signature,
at-least-once delivery through an outbox or a per-integration cursor with retries and
backoff, failure visibility through `lastDeliveryError`, and an audit event when the stream
itself is enabled, changed or disabled. "No new secrets exposure: events are already redacted
before they are written."

Checked on 2026-12-16: no open PR, spec or other issue covers #1431. `wiki/roadmap.md:128`
and `wiki/api-specification/events-catalogue.md:289` both list streaming as deliberately not
built, "worth its own spec".

## Problem

- The trail can only be pulled. `GET /api/v1/orgs/:org/events` pages it (`since`, `cursor`,
  `order=asc`), `GET /events/export` downloads a period, and the Atom feed carries the newest
  100 events. `web/docs/docs/features/audit-log.md:172` says "Streaming export to a SIEM
  (webhook or syslog) is not available yet."
- The webhook sender only knows incidents. `server/internal/notifications/webhook.go:54`
  (`WebhookPayload`) wraps an incident and a check, `Send` (line 164) is called by the
  notification job for an integration listed in a severity, and its retry budget is the
  default job policy (`server/internal/jobs/jobsvc/retrypolicy.go`: 2 retries, then the
  alert is dropped). A SIEM cannot accept that: a receiver outage must not lose events.
- Failure visibility is tied to incidents too: `lastDeliveryError`
  (`server/internal/handlers/integrations/chat_webhook_url.go:71`) reads the
  `incident_notifications` rows of the connection.
- Custom headers of a webhook live in the public `settings.headers` map
  (`webhook.go:229`), which `GET /integrations` returns to every member. A SIEM HTTP collector
  is authenticated by a header (`Authorization: ...`), so the token would be readable by
  non-admins and stored in clear. `credentials.ConnectionSecretFields`
  (`server/internal/crypto/credentials/conn_secrets.go:31`) seals `auth_token`,
  `signingSecret` and `signingSecretPrevious` only.

What already exists and must be reused:

- Every event row goes through `db.CreateEvent`, already redacted (`server/internal/audit`,
  `redact.go`). The stream adds no field and no redaction rule.
- A forward, gap-free read of the trail: `models.ListEventsFilter` with `Ascending`,
  `CursorTimestamp` / `CursorUID` and `SettledBefore` (`server/internal/db/models/event.go:504`),
  and `base.SettleWindow` (5 s, `server/internal/handlers/base/cursor.go:17`), which holds
  back rows that may still commit out of order. This is the "per-integration cursor" the
  issue names: no outbox table is needed, the `events` table is the outbox.
- The admin rendering of an event: `events.Service.renderPage` and `toResponse`
  (`server/internal/handlers/events/service.go:254`, `:285`), and `category`
  (`events/export.go:176`).
- Standard Webhooks signing and secret rotation: `signRequest`, `ensureSecrets`,
  `buildWebhookRequest`, `sendAndCapture` in `webhook.go`, the egress guard
  (`ValidateSenderURL`, `httpclientpool.NewGuardedClient`) and
  `jobdef.ClassifyHTTPStatus` / `ParseRetryAfter`.
- Periodic jobs: `periodicSweep` (`server/internal/jobs/jobtypes/self_rescheduling_sweep.go:56`),
  ensured at startup like `ensureEventsCleanupJob` (`job_startup.go:767`).

## Why a spec

- A new table, two job types, new API fields and endpoints, new event types, a new settings
  key with a sealing rule, an OpenAPI change.
- Correctness is the whole feature: ordering, no gap, no silent skip, a lease between
  replicas, and what happens to the one event type whose row changes after it is written
  (`auth.login_failed`).
- It sets the contract (wire event, sink interface, table) that parts 2 to 6 build on.

## Proposal

### 1. Vocabulary

- **Stream**: the audit delivery of one integration. One row of `audit_streams`. An
  integration has at most one.
- **Sink**: the code that sends a batch of events for one integration type. This spec ships
  the `webhook` sink. Parts 4 and 5 add `otlp-logs` and `syslog`.
- **Category**: the family of an event type, the part before the first dot (`auth`,
  `member`, `integration`, ...). It is the `type` filter of `GET /events` and the `category`
  column of the export. No second taxonomy: the issue's "credentials" are the `auth.token_*`
  types and stay in `auth`.

### 2. Data model

New table `audit_streams` (Postgres and SQLite, comments on every column per
`wiki/conventions/migrations.md`; a scratch migration in both engines):

| Column | Type | Meaning |
|---|---|---|
| `uid` | uuid PK | |
| `organization_uid` | uuid, nullable, FK cascade | Owner org. Null only for a server-wide stream (part 6) |
| `integration_uid` | uuid, nullable, FK cascade, unique | The integration that receives the events. Null only for a server-wide stream |
| `system_sink` | text, nullable, unique | Reserved for part 6 (`otlp`, `syslog`). Always null here |
| `enabled` | boolean | The admin's switch |
| `categories` | jsonb | JSON array of category names, never empty when enabled |
| `cursor_at`, `cursor_uid` | timestamptz, text | Sort key of the last event delivered. Delivery resumes strictly after it |
| `fold_state` | jsonb | Delivered `auth.login_failed` rows still inside their fold window: `{eventUid: {count, createdAt}}` (see §6) |
| `stop_after_at` | timestamptz, nullable | Set when the stream is being turned off: deliver up to this instant, then stop (see §7) |
| `stop_reason` | text, nullable | `disabled`, `integration_disabled`, `integration_deleted` |
| `consecutive_failures` | integer | Failed attempts since the last success |
| `failing_since` | timestamptz, nullable | Time of the first failure of the current run of failures |
| `last_error` | text, nullable | Error of the last failed attempt, capped at 1000 characters, never a secret or a header |
| `last_error_at`, `last_error_status` | timestamptz, integer | When, and the HTTP status if any |
| `last_error_event_uid`, `last_error_event_type` | text | The event the attempt stopped on |
| `last_success_at` | timestamptz, nullable | Last attempt that delivered at least one event |
| `next_attempt_at` | timestamptz | Earliest next attempt |
| `lease_owner`, `lease_until` | text, timestamptz | Delivery lease between replicas |
| `created_at`, `updated_at` | timestamptz | |

Check constraint: exactly one of `integration_uid` and `system_sink` is set. Index on
`(enabled, next_attempt_at)`. `organization_uid` and `integration_uid` are nullable from the
start so part 6 needs no SQLite table rebuild.

`models.AuditStream` plus the DB methods on both engines (`db.Service`): get by integration,
upsert, list due, claim lease (one guarded `update ... where lease_until is null or
lease_until < now`), save progress, save failure. Add the table to
`wiki/database-model/notifications.md` and the README index count.

`models.Capabilities` gains `CanStreamAudit`, true for `ConnectionTypeWebhook` only in this
spec (`server/internal/db/models/integration.go:129`).

### 3. The wire event

One JSON shape for every sink, defined once in a new package `server/internal/auditstream`
(`WireEvent`):

```json
{
  "uid": "0b0c6f8e-...",
  "eventType": "member.role_changed",
  "category": "member",
  "createdAt": "2026-12-16T09:12:44.512Z",
  "organization": { "uid": "5e6f7a8b-...", "slug": "acme" },
  "actorType": "user",
  "actorUid": "1a2b3c4d-...",
  "actorName": "alice",
  "actorEmail": "alice@acme.com",
  "sourceIp": "203.0.113.7",
  "userAgent": "Mozilla/5.0 ...",
  "targetUserName": "bob",
  "payload": { "target_type": "member", "target_uid": "...", "changes": { "role": { "from": "user", "to": "admin" } } }
}
```

It is the `EventResponse` item of `GET /events` as an org admin reads it (so `sourceIp`,
`userAgent` and the `auth` family are present: a stream is configured by an admin for a
system of record), plus `category` (as in the NDJSON export) and `organization`.
`incidentUid` and `checkUid` appear when the row has them. `sourceIp` is absent when
`audit.capture_ip` is off, because nothing was stored.

Rendering must not be copied: the actor and target name resolution of
`events.Service.renderPage` is exposed for the engine (an exported method, or the rendering
moved to a package both import if `jobtypes` cannot import `handlers/events`). One
implementation, two callers, and a test that a field added to `EventResponse` reaches
`WireEvent`.

### 4. Delivery engine

Package `server/internal/auditstream`:

```go
// Sink sends events of one stream, in order. accepted is how many leading
// events the receiver took; err is what stopped the batch (nil when all went).
type Sink interface {
    Deliver(ctx context.Context, target *Target, events []WireEvent) (accepted int, err error)
    MaxBatch() int // 1 for the webhook
}
```

`Target` carries the integration with decrypted settings, the egress guard and a logger.
Sinks are registered by connection type.

Two job types (`server/internal/jobs/jobdef/types.go`, neither publicly creatable):

- `audit_stream_sweep`: periodic, every 30 s, through `periodicSweep`, ensured at startup.
  It lists the streams that are due (`enabled`, `next_attempt_at <= now`, no live lease),
  skips those whose integration is disabled or whose type the operator policy forbids
  (`config.IntegrationTypeAllowed`), checks with one `exists` query that the stream has
  something to deliver (a settled event after its cursor in its categories, a fold
  follow-up due, or a `stop_after_at`), and enqueues one `audit_stream_delivery` job per
  such stream. An idle stream costs one query and no job row.
- `audit_stream_delivery` (`{"streamUid": "..."}`): claims the lease (2 min, renewed after
  each batch), then loops:
  1. Read up to 100 events of the org after the cursor, oldest first, with
     `SettledBefore = now - base.SettleWindow`, restricted to the stream's categories (the
     exclusions of §5 applied in SQL).
  2. Hand them to the sink in slices of `MaxBatch()`.
  3. After each slice, persist the cursor at the last accepted event, in its own statement.
     The cursor never moves past an event the receiver did not accept.
  4. Stop on the first error, after 500 events, or after 45 s. When events remain and
     nothing failed, set `next_attempt_at = now` so the next sweep continues.
  It always returns nil to the job worker: retries belong to the stream, not to the job
  retry policy.

Rules:

- **Order**: one stream delivers in `(created_at, uid)` order. An event is never sent before
  every earlier one was accepted.
- **At-least-once**: a crash between the send and the cursor write re-sends. Receivers
  deduplicate on the event `uid`.
- **No silent skip**: every failure, whatever the status code, leaves the cursor where it is
  and retries. A `401` or a `404` is a configuration error the admin fixes, and delivery
  then resumes with no gap. There is no "permanent" class that drops an event.
- **Backoff**: `next_attempt_at = now + step(consecutive_failures)` with steps 30 s, 1 min,
  2 min, 5 min, 15 min, 30 min, then 1 h, each through `jobsvc.Jitter`. A `Retry-After`
  (`jobdef.ParseRetryAfter`) replaces a shorter step. It never gives up while the stream is
  enabled.
- **After a failure, the next attempt offers the sink one event.** For a batching sink
  (part 4) this pins the event a receiver refuses.
- **A success** resets `consecutive_failures`, `failing_since`, `last_error*` and sets
  `last_success_at`.
- **An admin edit** of the integration or of the stream, and `POST .../audit-stream/retry`,
  set `next_attempt_at = now`: the fix is tried at the next sweep, not an hour later.
- **Where a new stream starts**: at the moment it is enabled (`cursor_at = now`). History is
  what the export is for. Disabling and enabling again starts from the new enable time.
- **Paused, not stopped**: while the integration is disabled (by an admin, after the last
  word of §7, or by the operator policy on its type), nothing is sent, the cursor is kept,
  and delivery resumes with the backlog when the integration is usable again. Only the
  stream's own switch stops a stream.
- **Retention**: when `cursor_at` is older than the audit retention horizon
  (`resolveAuditRetentionDays`), events were deleted before they could be delivered. The
  engine moves the cursor to the horizon and records `integration.audit_stream.skipped`
  with `reason: "retention"` (see §8), once.
- Logs never carry an event payload, a header or a secret. One `INFO` line per failed
  attempt is collapsed the way the job worker collapses repeats (1st, 2nd, 4th, 8th...).

Prometheus (`server/internal/prommetrics`, no org or integration label):
`solidping_audit_stream_events_delivered_total{sink}`,
`solidping_audit_stream_delivery_failures_total{sink}`,
`solidping_audit_stream_failing` (gauge: streams with `consecutive_failures > 0`).

### 5. Categories

- `models.EventCategories()` returns every family, derived from the `EventType` constants. A
  test fails when a constant's family is missing from it.
- Default set of a new stream when `categories` is omitted: `auth`, `member`, `integration`,
  `escalation_policy`, `oncall_schedule`, `status_page`, `maintenance_window`, `team`,
  `config`, `org`, `agent`, `private_region`.
- Opt-in: `check`, `incident`, `statuspage`, `status_update`, `region`, `discovery`.
- Never streamed, whatever the selection: `org.activation.*` (onboarding milestones, not
  audit facts) and `check.ai_usage`.
- Always streamed, whatever the selection: the `integration.audit_stream.*` events of the
  stream's own integration (§8), and `integration.updated` / `integration.deleted` of that
  integration. A stream always carries the events about itself.

### 6. Failed sign-ins fold

`auth.login_failed` is the one row that changes after it is written: repeats of the same
(org, email, IP) inside the fold window update `payload.count` of the first row
(`server/internal/audit/loginfailed.go:151`, `UpdateEventPayload`). A stream that sent the
row once at `count: 1` would hide a brute-force run from the SIEM, which is the receiver that
most needs it.

- When the engine delivers an `auth.login_failed` row it records `{count, createdAt}` under
  its uid in `fold_state`.
- At each run it re-reads the rows of `fold_state` (by uid). When `payload.count` is higher
  than the count delivered, it delivers the row again with the current payload, then stores
  the new count. Follow-ups go before new events of the same run.
- An entry is dropped once `createdAt + fold window + 1 min` is past and its last check ran
  (fold window from `cfg.Audit.FailedLoginFoldWindowMinutes`). The per-org hourly ceiling on
  created rows bounds the size of `fold_state`.
- A follow-up carries the same event `uid`. Receivers keep the highest `payload.count`.

### 7. Turning a stream off leaves a last word

An attacker with an admin session would turn the stream off first. So the last thing a
receiver gets from a stream is the event that says it was turned off.

- Disabling the stream, disabling the integration, or deleting the integration records its
  audit event first (§8, or the existing `integration.updated` / `integration.deleted`),
  then sets `stop_after_at` to that event's `created_at` and `stop_reason`. The stream keeps
  delivering with the settings it had, up to and including that event, then applies the
  change:
  - stream disabled: `enabled = false`. Enabling it again starts from that moment;
  - integration disabled: the stream is paused with its cursor on the last word. Enabling
    the integration again resumes from there, backlog included;
  - integration deleted: the stream row is removed.
- This lasts at most 1 hour after `stop_after_at`. A receiver that is down for longer does
  not get the last word, and the change is applied anyway.
- Integrations are soft-deleted (`deleted_at`): the delivery job loads the row of a stopping
  stream including a deleted one. The integration is unusable for anything else in the
  meantime. A soft delete does not cascade, so the engine deletes the `audit_streams` row
  itself when the stop of a deleted integration is applied.
- Narrowing the categories needs no such step: the `updated` event about the stream is
  always delivered (§5).

### 8. Events about the stream

New `models.EventType` constants, family `integration`, target = the integration, actor from
the context (`audit.Record`):

| Type | When | Payload (besides the target keys) |
|---|---|---|
| `integration.audit_stream.enabled` | a stream is enabled | `integration_type`, `categories` |
| `integration.audit_stream.updated` | its categories change | `categories_added`, `categories_removed` |
| `integration.audit_stream.disabled` | it is disabled | `integration_type` |
| `integration.audit_stream.skipped` | events were not delivered | `reason` (`admin`, `retention`), `from`, `to`, `skipped_count` (capped at 10000; absent when `reason` is `retention`: those rows are already deleted and cannot be counted) |

Add them to `wiki/api-specification/events-catalogue.md`, to the event labels of dash0
(every locale) and to the docs list of part 2. `integration.created` / `updated` /
`deleted` keep their meaning and are not replaced.

### 9. Webhook sink

In `server/internal/notifications` next to `WebhookSender`, reusing its helpers (extract what
is needed, do not duplicate the signing):

- One request per event. Body, a Standard Webhooks envelope:

  ```json
  { "type": "audit.member.role_changed", "timestamp": "2026-12-16T09:12:44.512Z", "data": { ...wire event... } }
  ```

  `type` is `audit.` + the event type. The prefix matters: `incident.*` events exist both as
  incident notifications (data = incident and check) and as audit events (data = the wire
  event). A receiver that gets both on one URL routes on the prefix. `timestamp` is the
  event's `createdAt`.
- Headers: `Webhook-Id` = the event `uid` (stable across retries: it is the deduplication
  key), or `<uid>.<count>` for a fold follow-up; `Webhook-Timestamp` = the time of the
  attempt (receivers reject old timestamps); `Webhook-Signature` over
  `{id}.{timestamp}.{body}` with the integration's signing secret, both secrets during a
  rotation. `Content-Type: application/json`, `User-Agent` as today.
- Custom headers from `settings.headers`, then from the new `settings.secretHeaders` (below).
  Neither can override the three signing headers.
- URL validated at each attempt through `ValidateSenderURL` and sent with
  `httpclientpool.NewGuardedClient` (30 s timeout). Status `>= 300`, a transport error or a
  timeout fails the attempt. The response body kept in `last_error` is capped and the URL is
  recorded through `redactURL`.
- The incident path of the webhook is unchanged, byte for byte. A webhook integration may
  carry incidents (through a severity), audit events, or both.

**`secretHeaders`** (webhook, both paths): a `settings.secretHeaders` object
(`{"Authorization": "..."}`) added to `credentials.ConnectionSecretFields` for the webhook
type, so it is sealed at rest and returned by name only (`settingsPrivateKeys`). The sender
applies it after `headers`. The existing plain `headers` keeps working. `sp apply` accepts
`${env:}` / `${param:}` references under it like any secret key. Extend
`settings_drift_test.go` so a form writing it is checked.

- The response carries the header names, never the values: a top-level
  `secretHeaderNames` (sorted) on `IntegrationResponse`, so the dashboard can list them.
- In a PATCH, `settings.secretHeaders` replaces the set of secret headers. A header sent
  with an empty string keeps its stored value, so a form can add or remove one header
  without retyping the others.
- A header name that is also in `headers` is refused (`400`), as are the three signing
  headers.

### 10. API

On the integration resource (`server/internal/handlers/integrations`), admin-only writes as
today (the `admin` group of `server/internal/app/server.go:2125`):

- `POST /orgs/:org/integrations` and `PATCH /orgs/:org/integrations/:uid` accept

  ```json
  "auditStream": { "enabled": true, "categories": ["auth", "member"] }
  ```

  - `400 VALIDATION_ERROR` when the type cannot stream (`CanStreamAudit`), when a category
    is unknown, or when `enabled` is true with an explicitly empty `categories`.
  - `categories` omitted on enable: the default set of §5. `auditStream` omitted on a PATCH:
    untouched.
  - The stream row and the audit event are written in the service, after the integration
    write succeeded.
- `GET` (list and detail) returns, when a stream row exists:

  ```json
  "auditStream": {
    "enabled": true,
    "categories": ["auth", "member"],
    "status": {
      "state": "failing",
      "lastSuccessAt": "...", "lastEventAt": "...",
      "consecutiveFailures": 7, "failingSince": "...", "nextAttemptAt": "...",
      "lastError": { "at": "...", "eventUid": "...", "eventType": "member.joined", "error": "status 503: ...", "httpStatusCode": 503 },
      "pendingCount": 312, "oldestPendingAt": "..."
    }
  }
  ```

  `state`: `active` (no failure), `failing`, `paused` (with `pausedReason`:
  `integration_disabled` or `type_disabled_on_server`), `stopping` (§7). `pendingCount`
  (capped at 1000) and `oldestPendingAt` are computed on the detail endpoint only.
- `lastDeliveryError` (`IntegrationResponse`) becomes the more recent of the incident
  delivery failure and the stream failure, with a new `source` field (`notification` or
  `audit_stream`). A failing stream therefore shows the existing "Last delivery failed"
  badge with no dashboard change. It clears when the stream succeeds.
- `POST /orgs/:org/integrations/:uid/audit-stream/test` (admin): sends one synthetic event
  through the sink, synchronously, and answers in the shape of `IntegrationTestResult`. The
  event is `integration.audit_stream.test`, envelope type `audit.integration.audit_stream.test`,
  with a random `uid`, the caller as actor, and it is not written to `events`. Works whether
  or not the stream is enabled, so an admin can test before enabling.
- `POST /orgs/:org/integrations/:uid/audit-stream/retry` (admin): `next_attempt_at = now`.
- `POST /orgs/:org/integrations/:uid/audit-stream/skip` (admin): moves the cursor to now and
  records `integration.audit_stream.skipped` (`reason: "admin"`, `from`, `to`,
  `skipped_count`). It is the only way an event is ever not delivered on purpose, it is in
  the trail, and the receiver gets that event next.
- OpenAPI (`server/internal/app/openapi/openapi.yaml`), `wiki/api-specification/integrations.md`.
  The demo write guard is a positive allowlist: the new endpoints stay refused there, add
  nothing to it.

### 11. Config as code

`channels[].auditStream` (`enabled`, `categories`) in the manifest of `sp apply`
(`server/internal/handlers/manifestapply/channels.go`, `checks.ExportDocument`) and in
`GET /orgs/:org/export`. The plan shows a change of it like any other field.
`wiki/features/config-as-code.md` gets one line.

## Out of scope

- NDJSON batches on the webhook (the issue: "if volume calls for it").
- A backfill of events older than the enable time. Use the export.
- The dashboard and the user docs (part 2), the stalled notice (part 3), other sinks.
- S3 sink and tamper evidence (hash chain), per the issue.

## Tests

Go, `testify/require`, `t.Parallel()`, on SQLite in `make test` and on Postgres for the DB
methods (`make test-postgres` in CI):

- Engine with a fake sink: order; cursor persisted per slice; a failure keeps the cursor and
  sets `next_attempt_at` per the steps; success resets the failure fields; the settle window
  holds back a row younger than 5 s (injected clock); two concurrent delivery jobs, only one
  holds the lease; the 500-event and 45 s budgets; an edit resets `next_attempt_at`.
- Positive control for "no gap": 1000 events written while the sink fails every third call,
  the sink ends up with every uid at least once and in order.
- Categories: default set, opt-in set, the never-streamed types, the always-streamed events
  about the stream itself with a selection that excludes `integration`.
- Fold: a row delivered at `count: 1` is delivered again at `count: 5`, with
  `Webhook-Id` `<uid>.5`; nothing more once the window is closed.
- Last word: disable, integration disable and integration delete each deliver their event
  and then stop; after 1 hour of failures the stream stops anyway.
- Retention: a cursor older than the horizon records one `skipped` event.
- Webhook sink against `httptest`: envelope, `audit.` prefix, signature verified with the
  Standard Webhooks algorithm, both secrets during a rotation, `secretHeaders` applied and
  unable to override the signing headers, egress guard refusing a private address, the
  incident payload of the same integration unchanged (golden).
- API: validation errors, non-admin `403`, list and detail shapes, `lastDeliveryError.source`,
  test / retry / skip, `secretHeaders` never returned in clear, the four new event types
  recorded with their payloads.
- `sp apply`: a manifest enabling a stream, a second apply is a no-op, export round-trips.

## Resolved open questions

Every question below is settled by its recommended answer, which the implementation follows (autopilot: recommended answer).

1. **Outbox table or cursor on `events`?** Recommended: cursor. The `events` table is
   already the ordered, redacted, retained record, and the forward read with a settle window
   exists. An outbox doubles the writes of every event for every stream.
2. **Envelope type.** Recommended: `audit.<eventType>`, so one URL can receive incidents and
   audit events without two shapes under `incident.created`.
3. **Failed sign-in follow-ups.** Recommended: re-deliver when the count grew (§6).
   Trade-off: a receiver sees the same `uid` several times and must keep the highest count;
   the alternative (send once) hides brute-force runs from the SIEM.
4. **Last word on delete.** Recommended: yes, including for a deleted integration, for at
   most 1 hour (§7). Trade-off: the deleted integration's URL is still called during that
   hour, for events up to the deletion only.
5. **Is audit streaming a paid entitlement?** Recommended: no. There are no feature toggles
   (`wiki/features/entitlements.md`), and the audit trail itself is not gated.

## Closing the issue

This spec does not close #1431 by itself: the last delivered part does. The implementing PR
body references it as `Part of #1431`.
