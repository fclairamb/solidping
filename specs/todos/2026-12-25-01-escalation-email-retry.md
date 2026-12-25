---
model: sonnet
effort: high
---

# An escalation email refused temporarily is never retried, and the audit row blames missing admins

GitHub Issue: https://github.com/fclairamb/solidping-business/issues/242

## Source

An SMTP relay answered `452 4.4.5 Rate limit exceeded, try again later` to an escalation email.
The page was marked `failed` and never sent again. The next email of the same escalation step left
at once and got the same reply. The incident's notifications then said `no_admins`, although an
admin had been found. The "resolved" email of the same incident hit the same refusal and was
delivered later, because it goes through a job that retries.

The report is right on the missing retry and on the wrong reason. One detail differs: the code has
no "last resort" fallback from a user to all admins. `all_admins` was simply the next target of the
step, sent in the same loop (`fanOutWithSeverity`).

## Problem

All paths are under `server/internal/`.

1. **No retry.** `sendEscalationEmail` (`jobs/jobtypes/job_escalation_step.go:1518`) sends inline.
   On any send error it marks the audit row `failed` and returns 0. `EscalationStepJobRun.Run` then
   returns nil, so the worker's retry policy never runs. The step job itself cannot be retried
   instead: it would page again everyone it already reached, on every channel.
   The `email` job (`sendFailure` in `jobs/jobtypes/job_email.go`) already classifies these errors:
   `email.ErrSendDeferred`, `isNetworkError`, `email.IsRetryableSendError`. The escalation path uses
   none of them, so our own send rate limit (`ErrSendDeferred`) loses a page too.
2. **A refusing relay is hit again at once.** Nothing in a step remembers a rate-limit reply, while
   `email.IsRateLimitSendError` documents that more mail makes the relay refuse longer.
   Also, `pageSchedule` and `pageAdminMember` fall back to the account address when no route
   delivered (`sent == 0`), so a temporary refusal triggers a second send, often to the same address.
3. **Wrong reason.** `pageAllAdmins` writes `skipped` / `no_admins` when it produced no page
   (`if count == 0`), not when it found no admin.

## Why a spec

- A new job type.
- Decisions the report leaves open: what the first attempt does, and what the audit says when
  admins exist but have no usable channel.
- Correctness depends on concurrency: an acknowledgment can arrive while a retry is waiting.

## Proposal

1. **New job type `escalation_email`** (`jobs/jobdef/types.go`, `jobs/jobtypes/registry.go`), in a new
   file `jobs/jobtypes/job_escalation_email.go`. Do not add it to `publiclyCreatableJobTypes`.
   - Config: `organizationUid`, `incidentUid`, `notificationUid` (the audit row), `address`,
     `locale`, `timezone`. The key must be exactly `incidentUid`, so that
     `jobsvc.CancelPendingForIncident` removes the pending job on ack, resolve and snooze.
     `notificationUid` makes each config unique, so `CreateJob` never merges two pages.
   - Store no subject, body or acknowledgment link. The link is a credential, so the job
     builds the email again at send time. This is why the existing `email` job is not reused.
2. **Share the rendering and sending** between the step and the new job: move the part of
   `sendEscalationEmail` that builds the view model, formats and calls `EmailSender.Send` into one
   function returning the message ID and the error. Same template, `ThreadID`, `SupportReplyable`,
   branding and language as today.
3. **First attempt stays in the step** (resolved question 1). On error:
   - Temporary (`ErrSendDeferred`, `isNetworkError` or `IsRetryableSendError`; put this test in one
     helper shared with `sendFailure`): create the `escalation_email` job, scheduled after
     `jobsvc.Jitter(jobsvc.EmailRetryPolicy.Delay(0))`, leave the audit row `pending`, log at WARN
     that it will be retried, and return 1. The page is on its way, so no fallback is sent.
   - The job cannot be created (or no job service): mark the row `failed`, return 0.
   - Anything else, such as an unknown mailbox: as today, `failed` and 0, and the fallback to the
     account address still applies.
4. **Relay refusing for its rate:** when `email.IsRateLimitSendError` or `ErrSendDeferred` is seen,
   remember it on the `EscalationStepJobRun` (a per-run field, like `sentPhones`). The other emails
   of this run create their audit row and go straight to the job, without calling the relay.
5. **The job's `Run`:**
   - Load the incident. If `incidentNeedsPaging` is false, or the audit row is no longer `pending`,
     do not send: end successfully with an output that says why. Use the services clock, as the
     step does. If the row is still `pending`, close it as `cancelled` with
     `CancelIncidentNotificationByUID`, which touches only the job's own row. This covers a retry
     clone created just after the cancel sweep. It does not cancel the incident's other pending rows:
     they may belong to notification jobs that will still deliver (paging suppressed on an open
     incident, acknowledged or resolved notices queued after the sweep), and
     `MarkIncidentNotificationSentByJob` only updates pending rows, so the audit would stay wrong.
     A deleted incident is a permanent error.
   - Success: `MarkIncidentNotificationSentByUID`, so the acknowledged and resolved notices, which
     read `sent` rows, reach this person.
   - Temporary error: leave the row `pending` while retries remain and return a retryable error.
     On the last attempt (`RetryCount >= RetryPolicyForJob(job).MaxRetries`, as in
     `NotificationJobRun.sendAndAudit`), mark it `failed` first.
   - `ErrSendDeferred`: `jobdef.NewDeferredError`, no retry consumed.
   - Permanent error: mark the row `failed`, return a permanent error.
6. **Retry budget:** give the type `EmailRetryPolicy` in `jobs/jobsvc/retrypolicy.go` (`retryPolicies`),
   with the mirrored constant and its equality test, like `jobTypeEmail`.
7. **`pageAllAdmins`:** count the admin members found, separately from the pages produced. Write
   `no_admins` only when that count is 0. Admins found and every send failed: no extra row. Admins
   found but nothing attempted (no address, every route off, or the severity excludes their
   channels): `skipped` with the reason `admins_unreachable` (resolved question 2). To tell the two
   apart, make the paging helpers report attempts, or check for rows of this step, cycle and source.
   The dashboard shows an unknown reason as plain words, so no UI change is needed.
8. **Docs:** in `web/docs/docs/configuration/notifications.md`, next to "An email that fails with a
   temporary error", say that escalation emails to people are retried too, and dropped once the
   incident is acknowledged, resolved or snoozed. Same change in the French version under
   `web/docs/i18n/fr/`. Regenerate or extend any list of job types a test or the wiki checks.

`direct_emails` in the `incident.escalated` event then counts a queued email as produced.

Out of scope: retries for the other direct channels of a step (Slack DM, SMS, voice, Telegram,
Discord, WhatsApp, web push).

## Tests

Backend, next to the existing ones (`job_escalation_step_email_test.go`, a new
`job_escalation_email_test.go`, `test/integration/incident_notifications_audit_test.go`). Use `acme`
placeholders.

- A 452 on the first send, then success: one email delivered, one audit row, `pending` then `sent`,
  and one `escalation_email` job in between.
- `ErrSendDeferred` in the step: queued, not `failed`.
- An unknown mailbox (550): row `failed`, no job, and the account-address fallback still runs.
- A 452 on a route email of an on-call user or an admin: no second email to the account address.
- Two email targets and a 452 on the first: the relay is called once, two jobs are queued.
- Incident acknowledged, resolved, or snoozed before the retry: nothing sent, row `cancelled`. Cover
  both the cancel sweep and a job that runs although the sweep missed it.
- Every attempt fails: `pending` until the last one, then `failed` with the SMTP error.
- The job row's config contains neither the acknowledgment link nor the rendered body.
- Admins found and every send refused permanently: `failed` rows only, no `no_admins`.
- No admin member: `no_admins`, as `TestAuditNoAdminsSkipped` checks today.
- An admin with no usable channel: `admins_unreachable`.
- `RetryPolicyForJob` returns `EmailRetryPolicy` for the new type, and `IsPubliclyCreatable` is false.

## To verify

- `isNetworkError` also matches "no such host" and "dial failed". Confirm that a misconfigured relay
  only leads to the bounded retries and ends `failed`.
- That a snooze ending before the retry was due leaves the row `cancelled` and the page unsent, while
  the later escalation steps still run.

## Resolved open questions

1. **First attempt.** Keep it in the step; only a temporary failure creates an `escalation_email`
   job. The page still leaves at once, and a permanently refused address still triggers the
   fallback to the account address. (recommended answer)
2. **Admins exist but nothing could be attempted.** Write a `skipped` row with the reason
   `admins_unreachable`. (recommended answer)

## Closing the issue

This spec closes fclairamb/solidping-business#242. The implementing PR body **must** carry
`Closes fclairamb/solidping-business#242`. When the spec is archived to `specs/done/`, verify the
issue is closed and, if not, close it by hand:

    gh issue close 242 --repo fclairamb/solidping-business --comment "Implemented by <PR or commit>; spec: <archived spec path>"
