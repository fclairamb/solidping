---
model: opus
effort: medium
---

# No email leaves a self-hosted instance for the seeded `admin@solidping.io`

GitHub Issue: https://github.com/fclairamb/solidping/issues/1726

## Source

Issue #1726, by the maintainer. A self-hosted instance has outgoing email and SSO configured, but no `SP_ADMIN_EMAIL`. Somebody signs in through SSO and asks to join `default`. The notification goes to `admin@solidping.io`, a mailbox of the project. The operator never hears of the request, and the requester's name, email and instance URL leave the instance.

The issue expects three things: no email of any kind to `defaults.Email`, a warning when one is dropped, and a dashboard notice with a link to change the address.

The report is right. It understates one point: a guard placed only where emails are sent would make an incident escalation look delivered (see Problem, point 3).

## Problem

Diagnosed by reading the code at `573f6ee96`; not replayed against a live SMTP server.

1. **Membership requests have no guard.** `notifyAdminsOfMembershipRequest` (`server/internal/handlers/auth/membership_requests.go:365`) emails every admin whose address is not empty. `enqueueSecretEmail` (`handlers/auth/service.go:801`) only checks `email.ValidAddress`. `isDefaultEmail` (`handlers/auth/email_change.go`) is used by the email-change flow alone: to refuse the seed as a new address, and to skip the notice to the old one.
2. **Every other path has the same gap.** Two families:
   - *Email jobs*, each with its own `ValidAddress` check or loop: `handlers/auth/service.go`, `regionsweep/orgs.go`, `sealingswitch/notify.go`, `opsnotifywire/wire.go`, `customdomain/alert.go`, `auditstream/notice.go`, `handlers/agentws/outdated.go`, and in `jobs/jobtypes`: `job_agent_outdated_sweep.go`, `phone_cap_notice.go`, `uptime_report_mail.go`.
   - *Direct sends*, with no job: `notifications/email.go` (incident alerts), `jobs/jobtypes/job_escalation_step.go:1546`, `handlers/members/provisioning.go:236` (paging nudge), `handlers/usernotifications/senders.go:58` (route test), `handlers/statussubscribers/handler.go:156` and `notifier.go:322`, `support/mirror.go:83`, `handlers/system/service.go:554` (SMTP test).
3. **A silent drop in the sender would be recorded as a delivery.** All of these end in `SMTPSender.Send` (`server/internal/email/sender.go`), which answers `Sent: false` with a nil error when email is disabled. Reusing that answer for the seed address is wrong: `sendEscalationEmail` ignores `Sent`, marks the audit row sent and returns 1, so the step counts a page that nobody received. `recipientBatch.record` (`notifications/email.go`) also counts a nil error as served.
4. **An unknown error would stop the other recipients.** In `recipientBatch.record`, an error that is neither transient nor a 5xx refusal ends the whole job. An alert to `[seed, alice@acme.com]` must still reach Alice, so the seed has to be filtered before that loop.
5. **The dashboard says nothing.** After the first password change, `mustChangeEmail` is false and nothing tells the admin that their address is not theirs.

## Why a spec

- A product decision the reporter did not settle: whether solidping.io is exempt ("may need an exception").
- More than 4 source files: the sender, about ten enqueue sites, the direct senders, the dashboard and its 8 locales.

## Open questions

1. **Is the hosted service exempt?** Recommended: **yes, when `deployment.mode` is `saas`**. There the project operates the instance, so mail to its own mailbox is legitimate, and dropping it could lose alerts. Trade-off: a third party who runs in `saas` mode keeps the leak. The alternative, no exemption, is simpler, but any hosted account, alert list or subscriber using that address stops receiving mail.

The rest of this spec assumes the recommended answer.

## Proposal

### Backend

1. **One predicate** in `server/internal/email`: `IsBlockedSeedAddress(address string) bool`. It parses the address, so `Admin <ADMIN@solidping.io>` matches too, and compares it with `defaults.Email` case-insensitively. It answers false in `saas` mode. The mode is set once at startup, process-wide, as `checkerdef/activation.go` does. The unset state blocks (fail closed). `isDefaultEmail` stays as it is: refusing the seed as a new address does not depend on the mode.
2. **Backstop in `SMTPSender.Send`**, which covers every path, present and future:
   - Remove the seed address from To, CC and BCC, and log a `WARN` with the subject: "Email not sent to the default admin address: change it to receive emails".
   - If no To remains, return a typed `ErrSeedAddress`. Never return a nil error.
   - The disabled check stays first: no warning when email is off.
   - Do not modify the caller's `Message`; work on a copy of the recipients.
3. **Enqueue sites.** Add a helper that combines `ValidAddress` and the predicate and logs the reason, and use it in the ten files of Problem point 2. No job row is created for the seed address. `enqueueSecretEmail` returns false, so an invitation to it reports `emailSent: false`.
   - Password reset keeps its generic answer to the caller, so nothing is revealed about the account.
4. **Email job** (`job_email.go`): a job already queued before the upgrade that gets `ErrSeedAddress` ends as done, with output `sent: false` and the reason. No retry, no failure.
5. **Incident alerts** (`notifications/email.go`): filter next to `ValidRecipients`, before `sendPerRecipient`. The other recipients are served. If none remains, return an error that says so, so that the audit row is failed and not sent.
6. **Escalation** (`job_escalation_step.go`): `ErrSeedAddress` takes the existing error branch, so the audit row is failed with the reason and the function returns 0. A step that reaches nobody is then handled as it is today.
7. **Test sends**: the SMTP test and the notification route test show the reason to the user. The paging nudge returns its error as it does now.
8. **Status subscribers and the support mirror**: check that `ErrSeedAddress` is not retried in a loop and does not stop the other recipients.

### Dashboard

- New `SeedEmailBanner` in `web/dash0/src/components/shared/`, modelled on `credentials-encryption-banner.tsx` (`Alert variant="warning"`), mounted next to it in `routes/orgs/$org.tsx`.
- Shown when the signed-in user's own email equals `DEFAULT_ADMIN_EMAIL` (`lib/forced-password-change.ts`), case-insensitively. Hidden while impersonating, in demo, and when `useDeploymentMode()` is `saas`.
- Text: no email can reach this account (alerts, membership requests, password resets) until its address is changed. Link to `/orgs/$org/account/profile`. `data-testid`: `seed-email-banner`, `seed-email-banner-link`.
- It disappears when the address is changed, without a reload. Usable on mobile.
- Strings in all 8 locales of `web/dash0/src/locales`. Add the banner to the design reference if its pattern is not there yet.

### Docs

`web/docs/docs/configuration/authentication.md`, "Email of the first admin": while the address is `admin@solidping.io`, a self-hosted instance sends no email to it, logs a warning and shows a banner. State the version that introduces it. Mention it in `web/docs/docs/installation/cloudron.md`, the case that surfaced the bug.

### Tests

Each absence is asserted next to a positive control.

- Membership request, only admin on the seed address: no email job, and the warning is logged. This must fail before the fix.
- Same with a second admin `alice@acme.com`: exactly one job, to her.
- Predicate, table-driven: exact, upper case, spaces, display name, another address of the domain, `saas` mode, mode unset.
- `SMTPSender.Send`: seed alone gives `ErrSeedAddress` and no connection; seed plus another sends to the other only; seed in CC or BCC is removed; email disabled gives no warning.
- Incident alert to the seed and Alice: Alice is served once. Seed alone: audit row failed.
- Escalation to the seed: audit row failed, 0 counted.
- Queued email job to the seed: done, `sent: false`, no retry.
- `first_login_email_test.go` asserts today that `password-changed.html` is queued to `defaults.Email` when the address is kept. That expectation is the bug: change it to no job.
- Vitest for the banner: seed address, another address, impersonation, `saas`. Playwright: the banner's link opens the profile page. Before and after screenshots in the PR.

## Out of scope

- Changing the seeded address, or making `SP_ADMIN_EMAIL` mandatory.
- Blocking other `@solidping.io` addresses.

## Closing the issue

This spec closes #1726. The implementing PR body **must** carry `Closes #1726`. The issue is closed when this spec is filed. When the spec is archived to `specs/done/`, verify that it is still closed and, if not, close it by hand:

    gh issue close 1726 --comment "Implemented by <PR or commit>; spec: <archived spec path>"
