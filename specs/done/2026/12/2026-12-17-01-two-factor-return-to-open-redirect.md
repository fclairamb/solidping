---
model: opus
effort: medium
---

# The two-factor enrolment page's `returnTo` lets `/\host` through (open redirect)

## Problem

Found by the security scan of 2026-12-17 (finding N1).

Severity: Low. Who can trigger it: anyone who can get a signed-in member to open a link. No account is needed. The victim only has to be signed in, and they need no other action.

- `safeReturnTo` (`web/dash0/src/api/client.ts:454-457`) accepts any value that starts with `/` and not with `//`.
  - `/\host` passes, and so does a path whose second character is a tab or a newline.
  - The browser normalises `\` to `/` for http(s) URLs and strips tabs and newlines, so `window.location.href = "/\host"` leaves for `//host`.
- The account security page reads `returnTo` from its search params (`web/dash0/src/routes/orgs/$org/account.security.tsx:46-52`, `:250`).
  - Once `enroll=required` is set and `/auth/me` says no enrolment is needed, it runs `window.location.href = safeReturnTo(returnTo) ?? …` (`:286-291`).
  - That holds right after the page loads for every member who already has a second factor, or whose org does not require one. The member does nothing.
- `redirectToTwoFactorEnrollment` (`client.ts:466-482`) forwards the login page's own `returnTo` through the same helper.
  - So a crafted login link that ends in a two-factor block carries the value too.
- Impact: the user leaves SolidPing for an attacker page right after a trusted SolidPing page, which is a good setup for phishing (a fake "session expired, sign in again" form).
- The strict guard already exists: `isSafeReturnTo` (`web/dash0/src/lib/login-destination.ts:284-291`).
  - It refuses `//`, `/\` and any scheme, and requires `${basepath}/orgs/`.
  - `safeReturnTo` was added beside it, in its weaker form, by the org-wide 2FA requirement (46e1a3240).
- Affected: v0.69.0 and later.

## Proposal

1. In `web/dash0/src/api/client.ts`, rewrite `safeReturnTo` on top of `isSafeReturnTo(value, basepath)` from `@/lib/login-destination`, with `basepath = import.meta.env.VITE_BASE_URL || ""`.
   - Also refuse any ASCII control character (`/[\u0000-\u001f\u007f]/`), because the browser strips tabs and newlines before it parses.
   - If `isSafeReturnTo` does not refuse control characters itself, add the check there instead, so the login flow is covered too and the two guards cannot drift again.
2. Keep the exported name and signature, so both callers (`client.ts:478`, `account.security.tsx:290`) keep working unchanged.
   - An in-app value outside `/orgs/` (for example `/d/…` without an org) then falls back to the org home. That is acceptable: every page the 2FA block interrupts is an org route.

## Tests

- `web/dash0/src/api/client.test.ts`, a table for `safeReturnTo`:
  - **Rejected (these fail before the fix):** `/\host`, `/\t/host` (with a real tab), `/\n/host`, `//host`, `https://host/x`, `javascript:…`, and an empty string.
  - **Positive control, kept:** `/orgs/acme/checks?q=1` (under the configured base path), returned unchanged.
- `web/dash0/src/lib/login-destination.test.ts` (or wherever `isSafeReturnTo` is tested): the control-character cases, if the check lands there.
- `web/dash0/e2e/org-require-two-factor.spec.ts` (or `account-security-2fa.spec.ts`), with a member who already has 2FA:
  - Open `/orgs/<org>/account/security?enroll=required&returnTo=` with a backslash value. The page stays on the app origin and lands on the org home.
  - Positive control: with `returnTo=/orgs/<org>/checks`, the page lands on the checks list.

## To verify

- Whether `isSafeReturnTo` already refuses a tab or newline after the first `/`. It does not seem to: it only checks prefixes. If it does not, a `/orgs/…` prefix still keeps it safe, but add the control-character check anyway.
