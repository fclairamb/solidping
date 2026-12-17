---
model: opus
effort: medium
---

# The forced password change asks again for the password typed seconds earlier

GitHub Issue: https://github.com/fclairamb/solidping/issues/1518

## Source

A German Unraid video tutorial (recorded on v0.43 or close to it) shows a first sign-in as the
seeded admin landing on the forced "set a new password" screen, which asks for the current
password again. The presenter: "we have to enter the current password again. What?". The forced
rotation itself was accepted without complaint.

Since v0.52.0 the first admin password is random and printed once in the container log
(spec `specs/done/2026/11/2026-11-19-01-first-boot-random-admin-password.md`), so the user now
copies a random string out of the log twice. The report is right: the screen and the API both
still require it.

## Problem

- `web/dash0/src/routes/change-password.tsx:155-167` always renders the `forced-password-current`
  field and sends it (`changePassword(next, current, …)` at line 73).
- `server/internal/handlers/auth/service.go:3636-3653` (`checkPasswordChange`) always verifies
  `req.CurrentPassword` against the hash when the account has a password, with no exception for a
  forced rotation.
- The login funnel (`web/dash0/src/contexts/AuthContext.tsx:660`) leaves through
  `redirectToPasswordChange()` (`web/dash0/src/api/client.ts:433`), a full page load
  (`window.location.href`). So the report's second idea, carrying the typed password to the
  forced screen in memory, does not work as is: memory is gone after the reload, and keeping the
  password in `sessionStorage` would expose it to any script of the origin.
- The freshness rule the report points at already exists: `requireRecentSignIn`
  (`server/internal/handlers/auth/factor_reauth.go:112`) accepts a session whose primary sign-in
  (`Claims.AuthTime`, copied through refreshes from the refresh row's `signed_in_at`) is less than
  `reauthSignInWindow` (10 min) old. It is used today for password-less accounts setting a first
  password (spec 2026-10-31-02).
- The install docs already say where the first password is
  (`web/docs/docs/installation/app-stores.md:14-16`), so the report's third idea is done.

## Why a spec

- Correctness hinges on authorization scope: dropping the current-password check on
  `POST /api/v1/auth/change-password` changes what a session token alone can do (take over the
  account's password). The rule must be bounded precisely (forced rotation only, fresh sign-in
  only) and tested.
- An API behaviour change (`currentPassword` becomes optional in one case), with the OpenAPI
  description to update.

## Proposal

### Backend

1. In `checkPasswordChange`, when the account has a password **and** `user.MustChangePassword` is
   true **and** `requireRecentSignIn(ctx)` passes, skip the current-password verification when
   `req.CurrentPassword` is empty. A non-empty `currentPassword` is still verified (a wrong one is
   still `INVALID_CURRENT_PASSWORD`). Keep the rate-limit bump before it.
2. Forced rotation but stale or unknown sign-in, and empty `currentPassword`: answer
   `403 REAUTHENTICATION_REQUIRED` (not `INVALID_CURRENT_PASSWORD`) so the screen can ask for it.
3. The "must differ" rule still holds: verify the new password against the stored hash and refuse
   it if it matches, whether or not the current password was sent (check how the rule is
   implemented today at `service.go:3655+` and keep it working without the current password).
4. Impersonation sessions never qualify (an admin impersonating a user must not rotate the user's
   password without it): check how impersonation tokens carry `AuthTime` and exclude them
   explicitly.
5. Update the OpenAPI description of `currentPassword` on the change-password request.

### Frontend

1. `change-password.tsx`: hide the current-password field by default and submit without it.
2. On `REAUTHENTICATION_REQUIRED` (helper in `web/dash0/src/components/security/reauth-errors.ts`),
   show the current-password field with a one-line explanation, and resubmit with it.
   This covers a tab restored long after sign-in (the `/auth/me` path at `AuthContext.tsx:580`).
3. `INVALID_CURRENT_PASSWORD` keeps its message.
4. i18n: the new explanation line in every locale of `auth.json`.

### Tests

- Go (`server/internal/handlers/auth/change_password_test.go` or `password_rotation_test.go`):
  forced rotation + fresh sign-in + no current password succeeds and clears the flag; forced +
  stale `AuthTime` + no current password is `ErrReauthenticationRequired`; not forced + fresh +
  no current password is still `ErrInvalidCurrentPassword`; forced + fresh + wrong current
  password is `ErrInvalidCurrentPassword`; impersonation is refused; new password equal to the old
  one is refused.
- Playwright (`web/dash0/e2e/forced-password-change.spec.ts`): sign in as the seeded admin, the
  current-password field is absent, the rotation succeeds with only the new password.
- Vitest (`web/dash0/src/routes/change-password.test.tsx`): the field appears after a mocked
  `REAUTHENTICATION_REQUIRED`.

### Docs

`web/docs/docs/installation/app-stores.md` (and its French translation) and the authentication
docs: the first sign-in asks for the logged password once, then only for the new one.

## Open questions

1. **Freshness window.** Reuse `reauthSignInWindow` (10 min), or a separate, shorter window for
   this case? Recommended: reuse it. Same threat model as setting a first password, one rule to
   reason about; a shorter window only adds a second constant.
2. **All forced rotations, or only the seeded admin?** `MustChangePassword` is a general
   capability (an admin can force it on any user). Recommended: all of them. In each case the user
   has just proved the password at sign-in; restricting to the seed would leave the same double
   prompt for every other forced user.

## Resolved open questions

1. Reuse `reauthSignInWindow` (10 min) for the forced-rotation freshness check; no new constant. (autopilot: recommended answer)
2. Apply it to every forced rotation (`MustChangePassword`), not only the seeded admin. (autopilot: recommended answer)

## Closing the issue

This spec closes #1518. The implementing PR body **must** carry a `Closes #1518` line so the
squash-merge closes it. When the spec is archived to `specs/done/`, verify the issue is closed
and, if the merge did not close it, close it by hand:

    gh issue close 1518 --comment "Implemented by <PR or commit>; spec: <archived spec path>"
