---
model: opus
effort: medium
---

# Password-reset, registration and invitation links sit in plain text in the email job's config

## Problem

Found by the security scan of 2026-12-18 (finding N1).

Severity: Low. Who can trigger it: anyone who can read the database (a backup, a replica, a SQL dump given to support), which is the threat that hashing these tokens was meant to cover. No API path exposes them to a non-admin.

- The server keeps only a hash of each one-time token, and says so:
  - password reset: "The plaintext token never lands on disk: a leaked DB snapshot has no way to mint a valid reset URL" (`server/internal/handlers/auth/service.go:3229-3233`);
  - registration confirmation: "Only sha256hex(token) is kept" (`service.go:2851-2855`, spec 2026-09-25-30);
  - invitations: "never holds the plaintext token: a reader of state_entries must not be able to rebuild a usable invite link" (`service.go:4217-4220`, spec 2026-09-26-02).
- The same tokens are written in plain text to the `jobs` table, inside the email job that sends them:
  - Reset: `resetURL` carries the token (`service.go:3213-3217`), and `enqueueEmail(ctx, "", …, templateData)` follows (`:3224`).
  - Registration: `confirmURL` (`service.go:2840-2846`).
  - Invitation: `inviteURL` (`service.go:4259-4264`).
  - `enqueueEmail` stores `TemplateData` as is in the job's `config` (`service.go:758-774`, `emailJobConfig.TemplateData` in `server/internal/jobs/jobtypes/job_email.go:43`).
- The finished job stays in the table for 48 h, then 24 h more soft-deleted (`server/internal/jobs/jobtypes/job_jobs_cleanup.go:17-22`). A reset link is valid for 1 h (`passwordResetTTL`, `service.go:2699`), an invitation for up to 7 days, and a pending registration for 3 days.
- Impact: whoever reads a database copy made inside those windows gets working links:
  - a reset link takes over the account, sessions included;
  - an invitation link joins the org with the invited role, admin included;
  - a confirmation link activates a pending account.

  That is exactly what the hashed storage in `state_entries` is meant to prevent.
- The reset and registration jobs are system jobs (`orgUID` ""), visible only to super admins in `/system/jobs`. The invitation job belongs to the org, so it is visible to the org's admins in `/orgs/:org/admin/jobs`. Those admins can already create invitations, so this exposure gives them nothing new.

## Proposal

1. Never persist a one-time token in a job config. Pick one way and apply it to all three emails:
   - **Recommended: seal the sensitive template values.** Encrypt the URL values with the server's credentials service (the system key for org-less jobs, the org DEK for invitations), store them in the config as an envelope, and open them in `EmailJobRun.buildMessage` (`job_email.go:216-245`) just before rendering. A database copy then holds only ciphertext, and the retry behaviour of the job stays the same.
   - Alternative: blank the token-bearing values in the job's config once the job ends (sent or given up). This is simpler, but the token stays readable while the job is pending or retrying.
2. Keep the job's `TemplateData` readable for everything else (locale, names, the SSO provider label), so the admin jobs view stays useful.
3. Add a comment at `enqueueEmail` (`service.go:744`) saying that a value carrying a credential must go through the sealing helper, and name the three call sites.

## Tests

- `server/internal/handlers/auth` service tests, one per flow (password reset, registration, invitation):
  - **Fails before the fix:** after the call, read the created email job's raw `config` from the database. It does not contain the plaintext token (the test knows it from the email sent through the job runner, or from the `InviteURL` of the invitation response).
  - **Positive control:** run the email job. The rendered message contains the full working URL, and following it succeeds (reset accepted, invitation accepted, registration confirmed).
- `server/internal/jobs/jobtypes/job_email_test.go`: a sealed value that cannot be opened (wrong key) fails the job with an explicit error, and never sends an email with an empty or placeholder link.

## To verify

- Whether other emails carry a credential in `TemplateData`: the email-change confirmation, the magic-link incident acknowledgment, the subscriber confirm and unsubscribe links, and the status-page subscriber digests. Include in this change every one whose token is stored hashed elsewhere.
- Whether `/system/jobs/:uid` and `/orgs/:org/admin/jobs/:uid` return `config` in full. If they do, the sealed envelope must render as an opaque value there.
