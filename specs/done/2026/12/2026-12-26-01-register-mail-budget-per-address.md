---
model: opus
effort: medium
pr: own
---

# Sign-up mails any address, account holders included, without a per-address budget

## Problem

Found by the security scan of 2026-12-26 (finding N1).

Severity: Medium. Who can trigger it: anyone, without an account, on an instance with email sign-up enabled (`auth.registration_email_pattern` set), for any address the pattern matches.

Paths are relative to `server/internal/handlers/auth/`.

- `Register` (`service.go:2967`) queues one email per accepted request. Nothing limits the emails to one address:
  - it bumps the per-address cooldown (`service.go:3040`) but discards the result, so the cooldown only holds back `ResendConfirmation`;
  - the daily cap of 5 (`resendMaxPerDay`, `pending_registration.go:195`) is only spent by the resend.
- The only limit is per client IP (`checkRegistrationPerIPLimits`, `registration_ip_limit.go:58`):
  - it is off by default on a self-hosted instance (`config.DefaultRegistrationMaxPendingPerIP` is 0 outside SaaS mode). Only the global API limiter is left, 1800 requests a minute per IP;
  - in SaaS mode it allows one sign-up a minute per IP. Signing up the same address again takes no new slot, so one IP can send about 1440 emails a day to one address, and each extra IP adds as many.
- #1844 (462a2fa74, in no release yet) widened the reach. A sign-up for a taken address used to send nothing. It now sends "You already have an account" (`service.go:3045`), so every account holder can be flooded, not only addresses without an account. That half should be fixed before the next release. The confirmation emails to addresses without an account had no per-address limit in the released versions either.
- Job deduplication does not contain it. `findAndUpdateExistingJob` (`server/internal/jobs/jobsvc/service.go:348`) merges identical "already have an account" jobs only while one is still pending, so a new one is accepted as soon as the last one is claimed. Confirmation emails carry a sealed token and never merge.
- Checked with a throwaway test: 8 sign-ups in a row for one address, each email job marked done before the next, queued 8 emails, with and without an account. 8 resends after that added none.

Impact:
- the mailbox of a chosen person is flooded with genuine emails from the instance;
- the flood uses the sender's reputation and quota, and the process-wide SMTP send rate when one is set (`server/internal/email/pacing.go`). Incident alerts go through the same sender, so they can be delayed.

The password reset (3 per user, `passwordResetMaxPerUser`), the resend and the subscriber emails already have a per-recipient budget. Sign-up is the one left out.

## Proposal

1. Add a per-address daily cap to `Register`, for example 5 per 24 h, with `bumpCounter` and its own key prefix, keyed on `resendAddressHash(address)` like the resend limits (`pending_registration.go`). Spend it after `checkRegistrationPerIPLimits`, whether or not the address has an account and whatever the per-IP limit is set to.
2. Over the cap, send no email in either branch. Do everything else as today: hash the password, write the pending entry, answer `registerSuccessResponse`. Never answer 429 for this cap: it would tell the caller that someone else signed up with that address.
3. Apply the cap in the same way in both branches, so that neither the response nor its duration tells a taken address from a free one. For the same reason, do not skip the email for a taken address only while the cooldown runs.
4. Keep the counter separate from `resendDailyKeyPrefix`. Someone whose sign-ups were used up by a third party can still ask for the email again, and one address gets at most the sum of the two caps a day.
5. Keep the cooldown bump: a resend right after a sign-up must still send nothing. Correct its comment, which reads as if it limited `Register` too.
6. Document the cap next to the sign-up limits in `web/docs/docs/configuration/authentication.md` and in the register section of `wiki/api-specification/auth.md`.

## Tests

In `server/internal/handlers/auth/pending_registration_test.go`, marking each queued email job done before the next sign-up, so that deduplication does not hide a missing cap:

- Regression, address with an account: more sign-ups than the cap queue exactly the cap's number of "already have an account" emails. Fails before the fix.
- Regression, address without an account: the same with confirmation emails. Fails before the fix.
- Both with `RegistrationMaxPendingPerIP` at 0, and with sign-ups from several client IPs.
- Another case of the same address spends the same cap.
- Positive control: once an address is over its cap, a sign-up for another address still queues its email, and the link in it confirms.
- Over the cap, status, headers and body are identical to a sign-up under it, for a free and a taken address.
- Over the cap, a resend after its cooldown still sends an email whose link confirms the last sign-up.
- After the 24 h window, a sign-up sends again.
- `TestSignUpThenSignInIsNoOracle` still passes.

## To verify

- The Playwright suites do not sign up one address more often than the cap in a run.
