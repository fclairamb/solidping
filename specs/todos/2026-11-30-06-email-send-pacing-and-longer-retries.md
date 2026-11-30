---
model: opus     # concurrency (process-wide rate limiter) and the shared job retry machinery
effort: medium
pr: own
---

# Email jobs give up after ~6 minutes of retryable SMTP errors, and bulk sends are not paced

GitHub Issue: https://github.com/fclairamb/solidping-business/issues/129

## Source

A scheduled uptime-report batch of about 100 emails, sent in one minute, got `failed to send email` / `dial failed: EOF` on almost half of its sends. Most recovered through retries, but 3 jobs ended `failed` with `retry_count = 2`, so 3 reports were never delivered (they were re-queued by hand later). The reporter's follow-up confirmed the root cause: the SMTP relay allows 5 connections per second per remote IP and drops any connection above that without an SMTP reply. go-mail reports this as `dial failed: EOF`, which is correctly classed as retryable. Successful sends never went above 5-6 per second during the batch, and everything above that rate failed.

The report is right on both counts. The retry window is too short, and the concurrency cap added for an earlier occurrence of the same symptom bounds concurrency, not rate.

## Problem

- **No rate limit, only a concurrency limit.** `server/internal/email/sender.go:43` (`acquireSendSlot`) is a process-wide semaphore sized from `email.max_concurrent_sends` (default 2, `server/internal/config/config.go:1337`). A successful send takes about 0.4 s, so 2 slots already give about 5 sends/s, which is at the relay's limit. A refused dial returns almost immediately, so the two job workers then burn through the queue in bursts well above it. The semaphore is taken at `sender.go:341`, around `DialAndSendWithContext`; each email opens its own SMTP connection.
- **Retry window of about 6 minutes.** `MaxRetryCount = 2` (`server/internal/jobs/jobsvc/service.go:26`) gives 3 attempts. `createRetryClone` (`service.go:993-1018`) has the steps 1 min / 5 min / 15 min, but with only 2 retries it uses `backoff[0]` and `backoff[1]`, so the 15 min step is never reached. The same cap is used by the reaper (`service.go:1090`). A relay that keeps refusing for more than about 6 minutes drops the email, even though the job logs `retryable: true` up to its last attempt.
- **No jitter.** `createRetryClone` schedules `time.Now().Add(delay)` exactly. Every job that failed in the same second comes back in the same second (17 attempts in a single second on the first retry wave), which recreates the burst that caused the failure.
- The final failure is logged at ERROR by the worker (`server/internal/jobs/jobworker/worker.go`, `Job failed` with `permanent: false`) once the 3 attempts are used up.

## Why a spec

- A new configuration setting (`email.max_sends_per_second`) and a change to the shared job retry machinery (per-job-type retry budget, jitter, a new "defer without consuming a retry" outcome) used by every job type and by the reaper.
- Correctness depends on concurrency: a process-wide rate limiter shared by every sender copy, and worker slots that must not be held while waiting.

## Proposal

### 1. Pace sends (main fix)

- New setting `email.max_sends_per_second` (env `SP_EMAIL_MAX_SENDS_PER_SECOND`) in `config.EmailConfig`, next to `MaxConcurrentSends`, default **3** (below the common 5/s per-IP relay limits), `0` = unlimited. Parse and validate it like `max_concurrent_sends` (`config.go:3047`).
- A process-wide token bucket in `server/internal/email/sender.go`, built once like `sendSlots` and shared by every sender (including the per-send copies a dynamic sender makes). Use `golang.org/x/time/rate` if it is already a dependency, otherwise a small bucket with an injectable clock. Take a token **before** the concurrency slot, so a send waiting for a token does not hold a slot.
- Bound the wait (a few seconds, for example 5 s). If no token is available in time, the send returns a dedicated sentinel error (for example `email.ErrSendDeferred`). The email job maps it to a new job outcome, **deferred**: the job is rescheduled 10-30 s later (random) **without** incrementing `retry_count`, and its worker slot is released. Nothing is kept in memory: pending jobs stay in the `jobs` table.
  - In `jobdef`, add a `DeferredError` (with a delay) next to `RetryableError`, and handle it in the worker next to `handleRetry`. Either reschedule the same row (`scheduled_at` moved forward, status back to `pending`, guarded like `CompleteRunningJob`) or create a clone with the same `retry_count`. Pick the one that fits the lease and reaper invariants, and document it in the code.
  - Log a deferral at DEBUG. It is the expected path of a large batch, not a fault.

### 2. Longer, jittered retries for email jobs

- Allow a per-job-type retry budget: the job definition can declare its own maximum retry count (and optionally its backoff steps). Email jobs use 1 min, 5 min, 15 min, 15 min, 30 min, for about 1 h in total. Every other job type keeps `MaxRetryCount = 2` and its current schedule. Both the worker path (`RetryJob`) and the reaper path (`reapOneStuckJob`) must read the same per-type budget.
- Add ±20 % random jitter to every backoff delay in `createRetryClone` (all job types), so the clones of one burst do not come back together. A Retry-After hint still only lengthens the delay, up to the last step.
- The final `Job failed` ERROR is logged only when the whole window is used up. The earlier retries stay at their current level.

### 3. Tests

- A fake sender that fails with an EOF dial error for 10 minutes, then succeeds: the email job ends in `success`, not `failed` (fake clock, or drive the retry clones by hand with their `scheduled_at`).
- With the rate set to N/s, a batch of M concurrent sends never goes above N per second (fake clock).
- A deferred job keeps its `retry_count` and is rescheduled 10-30 s later. A job deferred many times never ends in `failed` because of deferrals.
- Jitter: the delays of clones created in the same instant are spread within ±20 % of the step.
- A non-email job type still ends after 3 attempts (regression guard on the default budget).

### 4. Docs

- Document `email.max_sends_per_second` / `SP_EMAIL_MAX_SENDS_PER_SECOND` in `web/docs/docs/configuration/notifications.md` (and the env table of `web/docs/docs/installation/docker-compose.md` if it lists the email settings), with a note that relays often rate-limit connections per IP and that `max_concurrent_sends` alone does not cap the rate.
- CHANGELOG entry, written generically (no customer, relay host or batch detail).

### Out of scope

Reusing one SMTP connection for consecutive sends would avoid per-connection throttles entirely. It brings more edge cases (idle timeout, a connection cut mid-send, per-session message limits). Leave it for a later spec if pacing is not enough.

## Closing the issue

This spec closes fclairamb/solidping-business#129. The implementing PR body **must** carry the line `Closes fclairamb/solidping-business#129` so the squash-merge closes it. When the spec is archived to `specs/done/`, check that the issue is closed. If the merge did not close it, close it by hand:

    gh issue close 129 --repo fclairamb/solidping-business --comment "Implemented by <PR or commit>; spec: <archived spec path>"
