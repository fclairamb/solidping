---
model: sonnet
effort: high
---

# Email incident alerts give up after ~6 minutes on an SMTP rate limit, and their retries re-send to recipients already served

GitHub Issue: https://github.com/fclairamb/solidping-business/issues/137

## Source

Production, on a version that already ships the longer email retry budget
(`EmailRetryPolicy`). One organization had about 20 checks flapping for a few
hours; the server sent several hundred incident emails to the same two
recipients, and the SMTP relay started answering `452 4.4.5 Rate limit
exceeded, try again later` on `RCPT TO`. Three "check is back up"
`notification` jobs ended `failed` with `retry_count = 2`, about 5 minutes after
their first attempt (`Job failed` at ERROR, `retryable: true`,
`permanent: false`). One recipient never received the recovery emails. On one
job the log shows attempt 1 delivering recipient A then failing on B, and
attempts 2 and 3 sending to A again (rate-limited) and never reaching B.

The report is right on both counts (checked in the code below). It asks for:
email alerts on the long email retry budget, retries that only target the
recipients not yet delivered, a failure on one recipient not stopping the
others, backing off on a 4xx rate-limit reply, and a test where the 2nd of 2
recipients is refused with a 452 for 20 minutes, then accepted: each recipient
gets exactly one email and the job ends `success`.

## Problem

1. **Budget keyed on the job type only.** `server/internal/jobs/jobsvc/retrypolicy.go:79-81`
   gives `EmailRetryPolicy` (5 retries, 1/5/15/15/30 min) to job type `email`
   only. Incident emails go through `notification` jobs
   (`jobtypes/job_notification.go`, sender `notifications.EmailSender`), so
   `RetryPolicyFor("notification")` returns `defaultRetryPolicy`
   (`retrypolicy.go:53`, 2 retries, 1 min then 5 min) and the worker gives up
   (`jobworker/worker.go:540`) after ~6 minutes. The policy is read from the
   job type alone by three callers that only hold the job row: the worker
   (`worker.go:540`), `RetryJob`/`createRetryClone` (`jobsvc/service.go:983`,
   `:1008`) and the stuck-job reaper (`service.go:1139`). The notification
   config (`NotificationJobConfig`, `job_notification.go:40`) holds a
   `connectionUid` but not the connection type, so none of them can tell an
   email alert from a webhook or chat alert.

2. **Retries restart from the first recipient, and stop at the first failure.**
   `sendPerRecipient` (`server/internal/notifications/email.go:447`) loops over
   the recipients and returns on the first send error (`email.go:511-512`).
   A retry is a clone that copies the failed job's `Config` verbatim
   (`service.go:1001-1003`), so it carries no trace of what was delivered and
   runs the whole loop again: the recipient already served gets a duplicate
   (or consumes the relay quota again), and every recipient after the failing
   one is never tried within the attempt.

3. **No back-off inside an attempt.** On a 4xx reply the loop either stops
   (today) or, once it continues past failures, would immediately hit the
   relay with the next recipients. A 452 on `RCPT TO` names a per-sender or
   per-recipient quota; hammering it makes it worse.

4. **Related audit defect found while diagnosing.** The incident-notification
   audit row is created with the UID of the first job of the chain
   (`job_incident_reminder.go:249-251`, same in the escalation and manual
   sites), but `sendAndAudit` (`job_notification.go:377-412`) updates it by
   `jctx.Job.UID`, i.e. the clone's UID on a retry. A notification delivered
   on a retry therefore leaves its audit row `pending`, and a notification
   that exhausts its retries never marks it `failed` (retryable failures are a
   no-op, `db/postgres/incident_notification.go:140-143`, and the final
   failure is also retryable). `rootJobUID` (`job_notification.go:263`)
   already resolves the right UID.

## Why a spec

- A design decision the report leaves open: which notification jobs get the
  long budget (every email alert only, or every channel), and how a job-type
  keyed policy learns the channel type (the three callers above only have the
  job row).
- New state carried across a retry chain (delivered recipients), which touches
  the job config, the email sender and the retry clone; over the ~4 files /
  ~150 lines of a direct fix.
- Correctness hinges on duplicate versus lost alert delivery.

## Proposal

### 1. Long budget for email alerts

- Add `ChannelType string \`json:"channelType,omitempty"\`` to
  `NotificationJobConfig`, set at every site that builds one
  (`job_escalation_step.go`, `job_incident_reminder.go`,
  `handlers/incidents/service.go`, and any other `NotificationJobConfig{`).
  The connection is already loaded there (or cheap to load).
- Replace `RetryPolicyFor(jobType string)` with
  `RetryPolicyForJob(job *models.Job)` (keep `RetryPolicyFor` as the type-only
  lookup it wraps). For `notification` jobs whose config has
  `channelType == "email"`, return `EmailRetryPolicy`; everything else is
  unchanged. Switch the worker, `RetryJob`/`createRetryClone` and the reaper to
  it, so the three paths still agree on the cap. `jobsvc` cannot import
  `jobtypes`: read the field with a minimal local struct (like the
  `jobTypeEmail` mirror), with a jobtypes test asserting the JSON key matches.
- Jobs queued before the deploy have no `channelType` and keep the default
  budget: acceptable, they drain within minutes.

### 2. Retries only target undelivered recipients

- Add `DeliveredRecipients []string \`json:"deliveredRecipients,omitempty"\``
  to `NotificationJobConfig` (generic name: a future multi-target sender can
  reuse it).
- `EmailSender.sendPerRecipient` receives the already-delivered set (through
  the payload, e.g. `Payload.DeliveredRecipients`), skips those addresses,
  and reports back the addresses it delivered in this attempt (e.g. on
  `Payload`, like `DeliveryDetails`).
- Persist the union before the retry clone is made. Recommended: the
  notification run returns the retryable error wrapped with a config patch
  (`jobdef.RetryableError` gains an optional `Config json.RawMessage`, used by
  `createRetryClone` instead of `job.Config` when set). The worker path is the
  only one that has it; the reaper (a crashed attempt) keeps cloning the old
  config, which at worst re-sends to recipients served by the crashed attempt,
  same as today.
- Compare addresses case-insensitively, after the same normalization as
  `email.ValidRecipients`.

### 3. Keep going past a failed recipient, with back-off

- In `sendPerRecipient`, on a retryable send error, record it and continue
  with the next recipient instead of returning. Return, after the loop, the
  first retryable error (wrapped by `retryableSendError`) if any recipient
  failed, so the job retries with only the failed ones left.
- A non-retryable (5xx, permanent) failure on one recipient must not fail the
  others either: continue, mark that address delivered-or-abandoned (it must
  not be retried forever), and surface it in the audit transcript. If every
  remaining recipient failed permanently, return the permanent error.
- On a 4xx reply that is a rate limit (`421`, `452`, or the `4.4.5` /
  `4.7.x` enhanced codes; add an `email.IsRateLimitSendError`
  helper next to `IsRetryableSendError`, `server/internal/email/sender.go:431`),
  stop sending further recipients in this attempt: the remaining ones are
  left for the retry, which waits the policy's backoff. This is the
  "honour the step" back-off: no in-process sleeping.

### 4. Audit row follows the chain

- In `sendAndAudit`, update the audit row by `rootJobUID(ctx, jctx)` instead
  of `jctx.Job.UID`.
- When the final attempt fails with a retryable error (no retry left), mark
  the row `failed` (`retryable=false` on the call) so it doesn't stay
  `pending`. The run can tell it is the last attempt from
  `jctx.Job.RetryCount >= jobsvc.RetryPolicyForJob(jctx.Job).MaxRetries`.
- Include every attempt's transcript in `delivery_details` (append, capped
  with `models.CapBody`), so the row lists which recipients were served when.

### Tests

- `jobsvc`: `RetryPolicyForJob` returns `EmailRetryPolicy` for a notification
  job with `channelType: "email"`, the default for `"slack"`/`"webhook"`/no
  field, and `EmailRetryPolicy` for an `email` job. Reaper and worker caps use
  it (extend `retrypolicy_test.go` and the reaper test).
- `notifications` (`email_retry_test.go`): a fake SMTP sender with two
  recipients `alice@acme.example` and `bob@acme.example`, bob refused with
  `452 4.4.5` for the first N attempts. Drive the attempts through the retry
  clone path (worker + `createRetryClone`, or a loop that feeds each attempt's
  returned config into the next) with a fake clock covering 20 minutes:
  alice receives exactly one email, bob exactly one once accepted, the final
  job is `success`.
- A first recipient refused with a non-rate-limit 4xx (e.g. a temporary
  mailbox error) does not prevent the second from being sent in the same
  attempt; a first recipient refused with a rate-limit reply stops the
  attempt, and both are left for the retry.
- A permanent 5xx on one recipient: the other is delivered, the job does not
  retry the 5xx address.
- `jobtypes`: a notification delivered on a retry clone marks the audit row
  (created with the root job UID) `sent`; one that exhausts its retries marks
  it `failed`.
- All addresses in tests use `acme` placeholders.

### Docs

- Update the retry-budget comment block in `retrypolicy.go` and any doc in
  `docs/` that describes notification retries (grep `retry` under `docs/`).

## Open questions

1. **Which notification channels get the long (~1 h) budget?**
   Recommended: email only. A Slack, webhook or chat alert that arrives an hour
   late after the incident has moved on is noise, and those receivers already
   send Retry-After hints that the default policy honours (capped at 15 min).
   Trade-off: a long outage of a chat provider still drops alerts after ~6 min.
2. **Should a 5xx on one recipient fail the job?**
   Recommended: no; deliver the others, record the 5xx in the audit
   transcript, and end the job `success` if every other recipient was served.
   Trade-off: the job status no longer shows that one address bounced; the
   audit row does.

## Resolved open questions

1. Only email notifications get the long (~1 h) budget. Slack, webhook and chat
   notifications keep the default policy. (autopilot: recommended answer)
2. A 5xx on one recipient does not fail the job: deliver to the other
   recipients, record the 5xx in the audit transcript, and end the job
   `success` once every other recipient is served. (autopilot: recommended answer)

## Closing the issue

This spec closes fclairamb/solidping-business#137. The implementing PR body
**must** carry a `Closes fclairamb/solidping-business#137` line (solidping is
public: describe the bug generically, no organization, user, address or check
name from the report). When the spec is archived to `specs/done/`, verify the
issue is closed and, if the merge did not close it, close it by hand:

    gh issue close 137 --repo fclairamb/solidping-business --comment "Implemented by <PR or commit>; spec: <archived spec path>"
