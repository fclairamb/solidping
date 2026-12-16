---
model: fable
effort: high
---

# Nobody is told when an audit stream stays down

GitHub Issue: https://github.com/fclairamb/solidping/issues/1431

Part 3 of six (see the table in `2026-12-16-02-audit-stream-engine-and-webhook.md`).
**Implement part 1 first.** Independent of part 2.

## Source

Issue #1431, "Failure visibility: reuse `lastDeliveryError` and the 'Last delivery failed'
badge. After N consecutive failures, send an operator/org notice." And from
`wiki/roadmap.md:128`, one of the open questions of the roadmap entry: "how a self-hoster's
egress failure is surfaced without becoming a second incident source".

## Problem

After part 1, a stream whose receiver is down retries for ever and shows a badge on the
integrations page. Nobody looks at that page every day. A SIEM that stopped receiving for
three weeks is a finding in an ISO 27001 audit (Annex A 8.15, 8.16), and events older than
the retention window are lost for the stream. The people who can fix it (the org's admins)
must be told, once, in the channel they already read for this kind of fact.

Precedent: `customdomain.AlertDemoted` (`server/internal/customdomain/alert.go:70`) records
an audit event and emails every owner and admin through the `email` job, with the org's
branding and each reader's language. It deliberately does not open an incident: an incident
needs a check, and a failing integration is not an outage of what the org monitors.

## Why a spec

Two email templates in seven languages, two event types, a notice schedule that must not
flood, and a new column.

## Proposal

### 1. When

Evaluated by the `audit_stream_sweep` job (part 1 §4) on every run, for streams with
`failing_since` set. No new job type.

| Moment | Action |
|---|---|
| `now - failing_since >= 1 h` and no notice sent for this run of failures | first notice |
| 24 h after the first notice, still failing | reminder |
| every 7 days after that, still failing | reminder |
| first successful delivery after a notice was sent | recovery notice |

One hour is the seventh attempt with the backoff steps of part 1 (30 s, 1 min, 2 min, 5 min,
15 min, 30 min): the "N consecutive failures" of the issue, expressed as a duration because
the steps are not regular. A receiver that restarts or is redeployed never triggers it.

New columns on `audit_streams` (nullable, scratch migration on both engines):
`first_notice_at`, `last_notice_at`, `notice_count`. They are cleared by the recovery notice.
A stream that is `paused` (type forbidden by the operator) or `stopping` sends no notice.
Disabling the stream clears them without a recovery notice.

The update that claims a notice is guarded (`update ... where last_notice_at is not
distinct from <the value read>`), so two replicas running the sweep cannot both send.

### 2. What

Each notice does two things, like `AlertDemoted`:

1. **An audit event**, system actor, target = the integration, family `integration`:
   - `integration.audit_stream.failing`: `integration_type`, `failing_since`,
     `consecutive_failures`, `last_error` (as stored: capped, no secret), `last_error_status`,
     `pending_count` (capped at 1000), `reminder` (0 for the first notice).
   - `integration.audit_stream.recovered`: `integration_type`, `failing_since`,
     `recovered_at`, `outage_seconds`.
   Both are "events about the stream itself" (part 1 §5): the stream delivers them when it
   works again, so the SIEM holds the record of its own blind window.
2. **An email to every owner and admin of the org** (`ListMembersByOrg`, role at least
   admin, an address present), one `email` job each, in the reader's language and timezone
   (`server/internal/i18n/recipient`), with `email.ApplyOrgBranding`:
   - `audit-stream-failing.html`: subject "Audit events are not reaching <integration
     name>". Body: the integration name and type, since when, the last error and its HTTP
     status, how many events are waiting, that nothing is lost while the outage is shorter
     than the audit retention (give the retention in days, or "kept for ever"), and a button
     to the integration page (`<base URL>/d/orgs/<slug>/integrations/<uid>`, built like
     `mailDemoted` does). The reminder uses the same template with a line "Still failing
     after <duration>."
   - `audit-stream-recovered.html`: subject "Audit events are reaching <integration name>
     again". Body: how long it lasted, how many events were delivered late, and whether any
     were lost to retention (an `integration.audit_stream.skipped` event with
     `reason: "retention"` exists inside the outage).

No event payload, no header and no URL query string ever appears in an email. The receiver
URL is shown through `redactURL` (scheme, host, path).

Register the two templates wherever a template must be listed: the constants and the
`supportReplyableTemplates` classification of `server/internal/email/supportreply.go` (a
test requires every template to be in it; these two are replyable alerts), the catalogs of
`server/internal/i18n/locales/<lang>/alerts.json` for all seven languages
(`wiki/conventions/email-i18n.md`, `wiki/conventions/email-templates.md`), and a fixture for
each in `server/internal/handlers/emailpreview` (`fixtures_alerts.go`). Add the two event
types to `wiki/api-specification/events-catalogue.md`, to the dash0 event labels (every
locale) and to the "What is recorded" table of `web/docs/docs/features/audit-log.md`.

### 3. Not an incident, not a page

No incident, no on-call escalation, no chat channel. A stream failure is a fact about the
org's own tooling, addressed to its admins. An org that wants to be paged can monitor its
collector with a check.

### 4. Docs

`web/docs/docs/features/audit-log.md` § Streaming to a SIEM (created by part 2; create the
subsection here if part 2 is not merged yet): "When a stream has been failing for an hour"
with the schedule above and the two events. Refresh the French translation.

## Out of scope

- The notice for server-wide streams, which goes to the operator: part 6.
- A dashboard-wide banner.

## Tests

- Sweep with an injected clock: no notice at 59 min; one notice at 1 h (one event, one email
  job per admin, none for a plain member); nothing more until 24 h; a reminder at 24 h and
  at 8 days; recovery sends one recovery notice and clears the columns; a stream that
  recovers before 1 h sends nothing (positive control: the same stream at 1 h does).
- Two sweeps racing on the same stream send one notice.
- A paused or stopping stream sends nothing. Disabling a failing stream sends no recovery.
- Email rendering in each of the seven languages (follow `locale_alerts_test.go`): subject,
  the error line, the link; no payload and no query string in the body.
- The `failing` and `recovered` events are delivered by the stream once it works again,
  whatever its categories.

## Resolved open questions

Every question below is settled by its recommended answer, which the implementation follows (autopilot: recommended answer).

1. **Threshold.** Recommended: one hour of consecutive failures. Trade-off: shorter pages
   admins for a collector restart; longer leaves a real outage unseen for half a day.
2. **Who receives it?** Recommended: every owner and admin, as for the custom-domain
   demotion. A per-user opt-out is not built: this mail is rare by construction (at most
   three in the first week of an outage).
3. **Reminders.** Recommended: 24 hours, then weekly. An outage long enough to lose events
   to retention must not go quiet after one mail.

## Closing the issue

This spec does not close #1431 by itself: the last delivered part does. The implementing PR
body references it as `Part of #1431`.
