---
model: fable
effort: high
---

# The dashboard cannot turn on audit streaming for a webhook, and the docs say it does not exist

GitHub Issue: https://github.com/fclairamb/solidping/issues/1431

Part 2 of six (see the table in `2026-12-16-02-audit-stream-engine-and-webhook.md`).
**Implement part 1 first**: this spec only consumes its API.

## Source

Issue #1431: an **"Audit events"** option on a webhook integration (admin/owner only),
filterable by category, failure visibility through the "Last delivery failed" badge, and
docs: "Update `features/audit-log.md` (replace the 'not available yet' line) and the Webhooks
section of `configuration/notifications.md`. Add a short receiver example for one SIEM HTTP
collector."

## Problem

- The webhook form (`web/dash0/src/components/integrations/integration-form.tsx:364`, case
  `"webhook"`) has a URL and the signing panel. Nothing about audit events.
- Custom headers can only be set through the API (`notifications.md` § Webhook
  Configuration says so). A SIEM HTTP collector is authenticated by a header, so an admin
  cannot finish the setup from the dashboard.
- The integration page shows a failed delivery as "The last notification could not be
  delivered" (`web/dash0/src/routes/orgs/$org/integrations.$integrationUid.tsx:392`). A
  failed audit delivery is not a notification, and the page shows neither the backlog nor
  when the next attempt is due.
- The "Send test" button of a webhook sends an incident-shaped payload. There is no way to
  see what an audit delivery looks like on the receiving side before enabling it.
- `web/docs/docs/features/audit-log.md:172`: "Streaming export to a SIEM (webhook or
  syslog) is not available yet."

## Proposal

Frontend and docs only. Read the design reference first
(`web/dash0/src/routes/orgs/$org/design-reference.tsx`) and reuse its primitives; add a
missing one to the reference page in the same change. Every page stays usable on a phone.
Every string goes through i18n, in all dash0 locales (`en`, `fr`, `de`, `es`, `zh`, `pt-BR`,
`pt-PT`; pt-BR follows the existing dashboard terms, see
`wiki/conventions/dash0-translations.md`).

### 1. API client

`web/dash0/src/api/hooks.ts`: add `auditStream` (`enabled`, `categories`, `status`) and
`lastDeliveryError.source` to the `Integration` type, `auditStream` to the create and update
payloads, and three mutations: `useTestAuditStream`, `useRetryAuditStream`,
`useSkipAuditStream` (the endpoints of part 1 §10).

### 2. "Audit events" panel on the webhook form

A new panel under the signing panel, for the `webhook` type, built as a component that takes
the integration type so parts 4 and 5 reuse it unchanged
(`web/dash0/src/components/integrations/audit-stream-panel.tsx`):

- A switch **"Send audit events"** (`data-testid="audit-stream-enabled"`), off by default,
  with one sentence under it: "Every sign-in, membership, token and configuration change of
  this organization is sent to this endpoint, signed like the other deliveries. Delivery
  resumes where it stopped after an outage."
- When on, the **categories** as a checkbox list (`audit-stream-category-<name>`), labels
  from the existing `events:audit.families.*` keys (`web/dash0/src/locales/en/events.json`;
  add a key for any name of `models.EventCategories()` that has none). Two
  groups: "Security and configuration" (the default set of part 1 §5, pre-checked on first
  enable) and "Operations" (`check`, `incident`, `statuspage`, `status_update`, `region`,
  `discovery`, unchecked). "Select all" / "Select none" per group. Saving with none checked
  is refused with an inline message.
- A note when both are in use: "This integration also receives incident notifications. Audit
  deliveries have a `type` starting with `audit.`."
- The state travels in `IntegrationFormState` next to `settings` (it is a top-level field of
  the request, not a settings key), on the create page
  (`integrations.new.tsx`) and the edit page.
- Disabling asks for confirmation in the page (not a browser dialog): "Events recorded from
  now on will not be sent. Turning it on again later does not send them."
- Visible to admins and owners only; other members do not see the panel (the API refuses
  the write anyway, see `integrations-admin-gate.spec.ts` for the existing gate).

### 3. Secret headers

On the webhook form, a **"Request headers"** editor: rows of name and value, an "Add header"
button, a ghost `Trash2` button per row.

- A row is stored in `settings.secretHeaders` when "Secret" is checked, in `settings.headers`
  otherwise. "Secret" is pre-checked when the name looks like a credential
  (`Authorization`, `Proxy-Authorization`, `Cookie`, or contains `key`, `token`, `secret`,
  `password`).
- An existing secret header shows its name (`secretHeaderNames` of part 1 §9) and a
  placeholder pill, never its value. An untouched row is saved with an empty value, which
  the API reads as "keep the stored value"; a removed row is left out.
- `Webhook-Id`, `Webhook-Timestamp` and `Webhook-Signature` are refused inline.
- The `settings_drift_test.go` guard of the server reads this file: it must stay green.

### 4. Delivery status

On the integration page (`integrations.$integrationUid.tsx`), when
`integration.auditStream` exists, a card **"Audit event delivery"**
(`data-testid="audit-stream-status"`):

- State badge: Delivering (`active`), Failing, Paused (with the reason: "this integration is
  disabled" or "this integration type is disabled on this server", and a line saying that
  waiting events are sent when it is enabled again), Stopping.
- "Last event delivered" (`lastEventAt`, relative time with the absolute time as title),
  "Waiting" (`pendingCount`, shown as "1000+" at the cap, with `oldestPendingAt`).
- When failing: the error, its HTTP status, the event type it stopped on, since when
  (`failingSince`), the number of attempts, and when the next one is due.
- Actions, admins only: **Send a test event** (`audit-stream-test`, shows the result like
  the existing `webhook-test-result`), **Retry now** (`audit-stream-retry`, when failing),
  and **Skip waiting events** (`audit-stream-skip`, when failing). Skip opens an in-page
  confirmation that says how many events will not be delivered and that the skip is recorded
  in the audit log and sent to the receiver.
- The existing destructive alert keeps its place but its title depends on
  `lastDeliveryError.source`: "The last notification could not be delivered" for
  `notification`, "Audit events are not being delivered" for `audit_stream`.
- The list badge "Last delivery failed" (`integrations.index.tsx:484`) needs no change. Add
  a small "Audit" badge on rows whose stream is enabled.

### 5. Audit page

`web/dash0/src/routes/orgs/$org/organization.audit.tsx`: under the Export button, one line
"Send these events to your SIEM as they happen" linking to the integrations page (and to the
docs section). The four `integration.audit_stream.*` event types get labels in
`events.json` (every locale) and render like the other `integration.*` rows.

### 6. Docs

English pages under `web/docs/docs/`; refresh the French translation of each touched page
(`web/docs/i18n/README.md`). State the version that introduces the feature ("Since vX.Y",
the next release, never a version that is not released: check `CHANGELOG.md` and the release
PR).

- `features/audit-log.md`: replace the last line by a section **"Streaming to a SIEM"**:
  what a stream is, at-least-once and in order, deduplicate on `uid`, starts at enable time
  (the export covers the past), categories and their defaults, what is never sent, the
  failed sign-in follow-ups (same `uid`, growing `payload.count`), what happens during an
  outage (backoff up to one hour, nothing dropped, retention is the only limit), Skip, the
  "last word" when a stream is turned off, and the four `integration.audit_stream.*` events
  in the "What is recorded" table. One paragraph each for OTLP and syslog is added by parts
  4 to 6, not here.
- `configuration/notifications.md` § Webhooks: a subsection **"Audit events"** with the
  envelope (`type: "audit.<eventType>"`, `timestamp`, `data`), a full example body, the
  `Webhook-Id` rule (the event `uid`, or `<uid>.<count>` for a failed sign-in follow-up), the
  secret headers, and the delivery status. Update § Delivery failures
  (`lastDeliveryError.source`) and § Webhook Configuration (headers are now editable in the
  dashboard).
- **Receiver example for one SIEM HTTP collector**: Splunk HTTP Event Collector, raw
  endpoint (`https://<host>:8088/services/collector/raw`, a secret header
  `Authorization: Splunk <token>`), ten lines of setup and one search that lists the events.
  Verify the endpoint and header against the current Splunk documentation before writing it.
  Then a 30-line generic receiver (Python standard library) that verifies the signature and
  appends the event to a file, for the SIEMs that cannot take a webhook directly. Company
  names in examples are `acme`.
- `features/events.md` if it lists the ways to read events: add the stream.
- `wiki/roadmap.md` §3.1 and `wiki/api-specification/events-catalogue.md` § Not in scope:
  say that streaming shipped and point to the docs.

## Tests

- Component tests for the panel (default categories on first enable, none checked refused,
  header rows split between `headers` and `secretHeaders`).
- Locale parity and untranslated-value tests pass (`web/dash0/src/locales/*.test.ts`).
- Playwright (`web/dash0/e2e/`, side-car server per `wiki/testing/local-e2e.md`, never the
  `:4000` devloop), with a local HTTP receiver started by the spec:
  1. An admin creates a webhook integration, enables audit events, saves. An invitation is
     sent. The receiver gets `audit.integration.audit_stream.enabled` then
     `audit.member.invited`, each with a valid signature. This is the positive control of
     every "nothing is sent" assertion below.
  2. With only `auth` checked, a new invitation produces no delivery within the sweep
     interval plus the settle window, while a sign-in does.
  3. The receiver answers 500: the page shows Failing, the error and the waiting count; the
     list shows the badge. The receiver recovers, **Retry now**, the waiting events arrive in
     order.
  4. **Skip waiting events** empties the backlog and the receiver gets
     `audit.integration.audit_stream.skipped`.
  5. A member who is not an admin does not see the panel.
  6. Mobile viewport: the panel and the status card fit without horizontal scroll.
  The engine's 30 s sweep makes these slow: give the side-car a shorter sweep interval
  through the job's interval override rather than waiting in the test.
- Docs build (`make build-docs`) and `make lint-docs-media` if a screenshot is added.

## Resolved open questions

Every question below is settled by its recommended answer, which the implementation follows (autopilot: recommended answer).

1. **Where does the option live?** Recommended: on the integration form, as the issue says.
   A second entry point on the Audit page is a link, not a second form.
2. **Does a webhook that only streams audit events show "Send test" for incidents?**
   Recommended: yes, unchanged. Both tests exist side by side with distinct labels ("Send a
   test notification", "Send a test event").

## Closing the issue

This spec does not close #1431 by itself: the last delivered part does. The implementing PR
body references it as `Part of #1431`.
