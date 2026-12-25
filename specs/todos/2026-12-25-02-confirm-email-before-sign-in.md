---
model: opus
effort: high
---

# Tell a pending sign-up to confirm its email at sign-in, and let it send the email again

GitHub Issue: https://github.com/fclairamb/solidping-business/issues/245

## Source

Someone signs up, does not find the confirmation email, goes back to sign-in and gets "Invalid credentials" (in English, whatever the page's language). Nothing says that the account only waits for its confirmation, and the only way to get another email is to fill in the sign-up form again. The report is right on all three points.

Expected:
- the "Check your email" screen has a "Send it again" button with a cooldown, and a line about the spam folder;
- sign-in says "Confirm your email address first" when the address has a pending sign-up **and** the password matches its stored hash, and answers as today in every other case;
- the sign-in error is translated.

The issue tracker is private and this repository is public: write nothing specific to the reporter in code, tests, changelog or PR. Use `acme` placeholders.

## Problem

Paths are relative to `server/internal/handlers/auth/` unless they start with `web/`.

- `Register` (`service.go:2960`) stores a pending sign-up only as the state entry `email_registration:<email>` (3 days), with `passwordHash` and `tokenHash`. No user exists until `ConfirmRegistration` (`service.go:3098`), so `Login` (`service.go:891`) resolves nobody, spends one filler hash (`spendPasswordHash`, `username.go:124`), and returns `ErrInvalidCredentials`. `handleAuthError` (`handler.go:597`) turns that into the 401 `INVALID_CREDENTIALS`.
- The pending key keeps the case typed at sign-up, while `GetUserByEmail` compares `lower(email)`. A lookup by the typed identifier would miss `Alice@acme.com` against `alice@acme.com`.
- The success screen of `web/dash0/src/routes/orgs/$org/register.tsx` only links back to sign-in.
- `reportError` in `web/dash0/src/routes/orgs/$org/login.tsx` (line 411) shows `err.message`, the server's English sentence. `web/dash0/src/lib/account-refusal.ts` already translates by error code for sign-up; sign-in has no equivalent.

### The trap: the obvious fix is an account-enumeration oracle

`Register` deliberately answers the same for a new and a taken address (spec 2026-09-25-30), but stores nothing for a taken one. If sign-in reported pending sign-ups and nothing else changed, anyone could:

1. sign up as `alice@acme.com` with a password of their choice (same 200 in both cases);
2. sign in with that password: "Confirm your email first" means the address had **no** account, "Invalid credentials" means it **has** one.

Checking the password does not prevent this, since the attacker chose it. So a sign-up for a taken address must leave a pending entry too. The number of password hashes must also not depend on whether a pending entry exists.

## Why a spec

- A new API endpoint (resend), a new error code and an OpenAPI change.
- Correctness hinges on authentication and anti-enumeration.
- A product decision the issue did not settle (see Open questions).
- Well over 4 files and 150 lines.

## Proposal

### 1. Pending sign-ups (`service.go`, `registration_ip_limit.go`)

1. One helper builds the pending key from the lowercased address. Use it in `Register`, `ConfirmRegistration` and the new code, and lowercase the address in `registrationIPKey` too. `ConfirmRegistration` falls back to the address as written in the token entry, so links already sent for a mixed-case address keep working. Keep the address as typed in the entry's `email` value.
2. For a taken address, `Register` follows the same path as for a new one: hash the submitted password (this replaces `registerAntiEnumFiller`), write the pending entry and its per-IP slot. It writes **no** `registration_token:` entry, so this pending sign-up can never be confirmed. `ConfirmRegistration` keeps its `ErrEmailAlreadyTaken` check.
3. The email sent for a taken address is a new template, "You already have an account", linking to sign-in and to password reset, with no token (open question 1). It is written in the account's own language (`recipient.ForUser`), never in the locale the request sent. Its enqueue happens where the confirmation email's does.
4. A pending entry never authenticates anybody. It can only change which refusal is returned.

### 2. Sign-in (`service.go`, `handler.go`, `../base/base.go`)

1. New `ErrEmailNotConfirmed`, answered by `handleAuthError` as `403 EMAIL_NOT_CONFIRMED`, "Confirm your email address first". 403 like `LOCAL_LOGIN_DISABLED`: the credentials are right, the account is not usable yet.
2. In `Login`, only after `checkLoginCredentials` returned a refusal that is `ErrInvalidCredentials` (so after the local password **and** LDAP; `ErrAgentAccount` wraps it and takes the step too), run one extra step for **every** identifier:
   - load the pending entry of the lowercased, trimmed identifier (always one lookup, a known account included);
   - entry found: `passwords.Verify` against its `passwordHash`; otherwise `spendPasswordHash`;
   - match: return `ErrEmailNotConfirmed`; anything else, a failed lookup included (log it): return the original error untouched.
3. Every such refusal then costs one lookup and one hash more than today, whoever the identifier names and whether or not a sign-up is pending. Never skip the filler hash: skipping it would reveal pending sign-ups by timing. A successful sign-in costs nothing more. Other errors (database, directory, local login off) are unchanged.
4. `recordLoginFailed` keeps the reason `invalid_credentials` in both cases. The audit log belongs to the org named in the request, whose admins must not learn that an address has a pending sign-up. Do not log the distinction with the address either.

### 3. Resend endpoint

`POST /api/v1/auth/resend-confirmation`, public, body `{ "email": "alice@acme.com" }`, next to `/register` in `../../app/server.go:934`.

1. Handler: `writeLocalLoginDisabled` first, then the same 422 validation of a missing email as `RequestPasswordReset` (`handler.go:779`). A malformed address gets the uniform 200.
2. Per-IP limit first, whatever the address: 5 a minute with `bumpCounter`, own key prefix, client IP from `h.trustedClientIP(req)` (not `ExtractRemoteAddr`). Over it: `429 RATE_LIMITED` with `Retry-After: 60`.
3. Per-address limits, keyed on the SHA-256 of the lowercased address and bumped for **any** address, pending or not: 1 per 60 s, and 5 per 24 h. Over either: the same 200, nothing sent. Never a 429 here: it would tell a caller that someone else just signed up or asked for an email at that address. `Register` bumps the 60 s counter in both of its branches, so an email just sent is not sent again.
4. Every other case answers 200 with one constant body, like "If a sign-up is waiting for confirmation at that address, a new email has been sent."
5. A pending entry exists and no account does: mint a new token and send `registration.html` in the locale and timezone of the entry's preferences. The account exists: send the "You already have an account" email again. No entry: nothing.
6. **Links already sent keep working.** The first email may simply be late, so a resend must not kill it. It also must not rewrite the pending entry: a read-modify-write could undo a concurrent sign-up, or bring back an entry a concurrent confirmation just deleted. So a resend only writes a new `registration_token:<hash>` entry, which carries the `tokenHash` of the pending entry it belongs to. `ConfirmRegistration` accepts a token when its own hash equals the pending `tokenHash` (as today), or when the hash it carries does. A new sign-up for the address changes the pending `tokenHash`, so it still voids every older link, resent ones included.
7. The new token expires with the pending entry, not later. `registration.html` states "3 days" today: pass the real remaining time, so a resent email does not promise more.
8. Timing: lookups and counter bumps run in the same order for any address. The work only a pending address needs (token write, job insert) must not delay the response: run it after the answer is decided, on a context detached from the request, bounded by a timeout, with errors logged without the address. Tests need a way to wait for it. If the codebase already has a pattern for this, use it.

Also: `openapi.yaml` (the endpoint, the new 403 of `/auth/login`), the regenerated client, `demoUnauthenticatedRoutes` in `../../app/demo_guard_route_table_test.go`, and `wiki/api-specification/auth.md` and `errors.md`. The register section of `auth.md` calls the taken-email no-op deliberate: update it and point to this spec.

### 4. Dashboard (`web/dash0`)

1. A shared component, used by the "Check your email" screen and by the sign-in page when it gets `EMAIL_NOT_CONFIRMED`: a "Send it again" button and a line about the spam folder.
   - The button is disabled while sending and for 60 s after each send, with the seconds left in its label. On the sign-up screen the countdown starts at once, since an email just left. On sign-in it starts enabled.
   - Success is announced in a `role="status"` line. A 429 shows a translated message and restarts the countdown from `retryAfter`.
   - It sends to the address that was submitted, not to what the input holds now.
   - `data-testid`: `resend-confirmation-button`, `resend-confirmation-status`, `confirmation-spam-hint`.
2. `src/lib/sign-in-error.ts`, on the model of `account-refusal.ts`: translate by code (`INVALID_CREDENTIALS`, `EMAIL_NOT_CONFIRMED`, `LOCAL_LOGIN_DISABLED`, `RATE_LIMITED`), and fall back to the server's message. Use it for the password form. Clear the "confirm first" state on the next attempt.
3. Every new string in all 13 locales of `web/dash0/src/locales/` (de, en, es, fr, it, ja, ko, pl, pt-BR, pt-PT, ru, uk, zh), and the new email's strings in every locale of `server/internal/i18n/locales/`. `locale-parity.test.ts` and `untranslated-values.test.ts` must pass without a new allowlist entry.
4. Reuse the primitives of the design reference. Usable on mobile.

## Tests

Backend (`server/internal/handlers/auth/`, SQLite; the counters and token flow on Postgres too):
- Sign-in with the pending password: 403 `EMAIL_NOT_CONFIRMED`, also with another case of the address. No session, cookie or user is created.
- Sign-in with a wrong password on a pending address: status, code and body byte-identical to an unknown address.
- **Oracle test**: sign up a free and a taken address with the same password, then sign in with it, then with a wrong one. The answers are byte-identical between the two addresses at each step.
- An account with a pending entry on its address still signs in with its own password, and its password hash is unchanged.
- Expired pending entry: 401 as today. After confirmation: normal sign-in.
- Hash count (extend `TestLoginRefusalHashesOnce`, `username_test.go:194`, counting verifications as well): the same total for unknown, known, passwordless and pending identifiers, right after a refusal.
- LDAP accepts the password while a sign-up is pending: LDAP signs in.
- The audit entry is the same with and without a pending sign-up.
- Resend: status, headers and body byte-identical for pending, unknown, taken and malformed addresses, and for a pending address in cooldown. A job is queued for the pending one only (a different one for the taken one). This absence assertion has the pending case as its positive control.
- Resend right after sign-up sends nothing; after 60 s it sends; the sixth in 24 h sends nothing; the sixth in a minute from one IP is 429 with `Retry-After`, for unknown addresses too. Concurrent resends queue one email.
- The first link and the resent link both confirm; once one is used the other answers 410. A second sign-up voids both.
- `TestRegisterTakenEmailBehavesLikeSuccess` (`register_anti_enum_test.go:141`) asserts the old no-op: change it on purpose. A taken address now has a pending entry, no token entry, and the "already have an account" email, which contains no confirmation link.
- Local login off: the resend endpoint answers 403 `LOCAL_LOGIN_DISABLED`.

Frontend:
- Vitest for `sign-in-error.ts`: each code, an unknown code, a non-`ApiError`.
- Playwright: sign up, see the spam hint and the disabled countdown button, then an enabled one that sends (use a fake clock, never a real 60 s wait); go to sign-in with the right password and see the confirm message and the button; with a wrong password see neither.
- Playwright: "Invalid credentials" is translated with the page in another language.

## To verify

- Other clients of `POST /auth/login` (the CLI in `server/pkg/cli`, the mobile app) handle a 403 with an unknown code by showing its message.

## Open questions

1. **What happens when someone signs up with an address that already has an account?** Something must change there, or the new sign-in message reveals which addresses have accounts (see "The trap").
   - **Recommended:** store an unconfirmable pending entry, and email "You already have an account" with links to sign in or reset the password. Outsiders see no difference, and the owner who forgot they had an account gets a way out. Trade-off: such an address now gets an email where it got none, under the same limits as any sign-up.
   - Alternative: the entry without the email. Smaller, but that owner is told to confirm an email that never comes.
   - Alternative: drop the server-side message, and have the browser that signed up remember the address and show the hint itself. Nothing to leak, but no help from another device, and not what the issue asks.
2. **Should resending require the password as well?** **Recommended:** no, the address alone, as for a password reset. The per-address limits bound the abuse, and `Register` already lets anyone trigger this email.

## Closing the issue

This spec closes `fclairamb/solidping-business#245`. The implementing PR body **must** carry `Closes fclairamb/solidping-business#245`. When the spec is archived to `specs/done/`, verify the issue is closed and, if not, close it by hand:

    gh issue close 245 --repo fclairamb/solidping-business --comment "Implemented by <PR or commit>; spec: <archived spec path>"
