---
model: opus
effort: high
pr: own
automerge: false
---

# Password sign-in only accepts an email address: add an optional username

GitHub Issue: https://github.com/solidping/solidping/issues/1751

## Source

Issue #1751, relayed from the SolidPing Discord. On a self-hosted, LAN-only instance with one user, typing a full email address at every sign-in is tedious. The issue asks for an optional username, accepted next to the email with the same password. 2FA stays as it is, and the email stays on the account for notifications and recovery.

A repo member answered the three "To decide" questions in the comments and proposed a design with mockups. This spec adopts it, except where the code contradicts it (see **Departures from the proposal**).

## Problem

Read in the code at `3c01a587b`; nothing was run.

- `users` has no handle besides the email: `models.User` (`server/internal/db/models/auth.go`), table created in `001_v0_1_0.up.sql` on both engines, unique on `lower(email)` where `deleted_at is null`.
- `Service.Login` (`server/internal/handlers/auth/service.go:868`) resolves the typed value with `GetUserByEmail` only. A user with a local password is checked against it, and LDAP is never tried. Anyone else, unknown identifiers included, goes to `authenticateViaLDAP` (`ldap_service.go:368`) with the typed value.
- The login form is `<Input type="email">` (`web/dash0/src/routes/orgs/$org/login.tsx:827`), so the browser refuses a value without `@`.
- The CLI cannot send one either. `client.go:321` wraps the value in `openapi_types.Email`, whose JSON encoding rejects anything that is not an address.

## Why a spec

- A database migration, on both engines.
- An API change: `PATCH /auth/me`, the user payloads, `LoginRequest`.
- Correctness hinges on authentication (identifier resolution, LDAP fallback, enumeration) and on a uniqueness race.
- Well over 4 source files.

## Decisions

The issue's three questions:

1. **Everywhere, not only self-hosted.** One code path and one index for both modes.
2. **Grammar:** 3 to 32 characters, `a-z`, `0-9`, and `.` `_` `-` in the middle, starting and ending with a letter or digit: `^[a-z0-9][a-z0-9._-]{1,30}[a-z0-9]$`, ASCII only. The value is trimmed and lowercased first. No `@`, so a username never looks like an address.
3. **No prompt on the first-login screen.** The field lives in **Account → Profile**.

The rest:

4. **Reserved names** (`admin`, `administrator`, `root`, `system`, `support`, `security`, `solidping`) are refused with a 400, **except for a super admin**. The person this issue is about runs a single-user instance and is likely to want `admin`.
5. **A PAT, an impersonation session and the demo account cannot set or clear a username**, as for the email.
6. **No password confirmation.** A username opens nothing without the password.
7. **Attempts are rate limited**, because the 409 tells a signed-in user that a name exists.
8. **Changes are audited** as `auth.username_changed`.
9. **Passkey sign-in ignores a typed username** and uses the browser's passkey picker.
10. **A super admin sees usernames in the user directory but cannot edit them** in this version.

## Departures from the proposal

| Proposal | Here | Why |
|---|---|---|
| Once a local user is resolved, send `user.Email` to LDAP instead of the typed value | Typed value first, then `user.Email` only when the directory has no such entry | With `(uid=%s)`, a user who signs in as `alice` today and then sets `alice` as username would be searched by email and locked out |
| A matched username follows the same rules as a matched email | A wrong local password on a username match still falls through to LDAP | With a `uid` filter, anyone could take `alice` as username and stop the directory's Alice from signing in |
| The unknown-username path "is no worse than today's unknown-email path" | The unknown path does the same hashing work | Usernames are much easier to guess than addresses. Today an unknown address answers without hashing anything |
| Route passkey begin through the resolver | Leave `beginLoginCeremony` on the email only | It returns the credential ids of a known account, so usernames would become probeable. Registration requires resident keys (`passkey_service.go:86`), so the picker works for every passkey |
| No guard mentioned for PATs, impersonation or demo | Refused, like the email change | `changeOwnEmail` (`email_change.go:254`) refuses them because the email is a sign-in identifier |
| Reserved for everyone | Reserved except for super admins | See decision 4 |
| No audit event for a change | `auth.username_changed` | An org admin sees a member's email change today |

## Proposal

### 1. Schema and model

- Next migration, `065_v0_77_0.tx.{up,down}.sql`, in both `db/postgres/migrations` and `db/sqlite/migrations`. `064_v0_76_0` is tagged, so it is frozen. If `main` has gained an untagged `065` by then, add a section to it; if `065` is tagged, take the next number. See `wiki/conventions/migrations.md`.
  - `alter table users add column username text` (`if not exists` on PostgreSQL), with the constraint `users_username_lowercase check (username = lower(username))`: the name is always stored lowercase. NULL means "no username". Column comment on PostgreSQL, inline comment on SQLite.
  - `create unique index if not exists users_username_idx on users (username) where deleted_at is null`, the same on both engines. Both allow several NULLs in a unique index. Don't add `and username is not null` to the predicate, as the issue proposes: SQLite then scans the table for the lookup below (checked with `explain query plan`).
  - Down: drop the index, then the column.
- `models.User.Username *string`. `UserUpdate.Username *string` and `ClearUsername bool` (the clear flag wins, like `ClearEmailVerifiedAt`), applied in both `UpdateUser`.
- `GetUserByUsername(ctx, username)` on `db.Service`, in both engines: `username = ?` with the lowercased value, and `deleted_at IS NULL`. Update the test doubles that implement the interface (`notifications/slack_test.go`).
- `db.AnonymizeUser` (`db/useranonymize.go:74`) sets `username = NULL`; update its doc comment. This is about erasure: the partial index already frees the name once `deleted_at` is set.

### 2. Validation

New `server/internal/handlers/auth/username.go`:

- `normalizeUsername(raw)` trims, lowercases and applies the grammar, else `ErrInvalidUsername`.
- The reserved list, else `ErrUsernameReserved`, skipped when `user.SuperAdmin`.

### 3. Sign-in

In `Login`, rename the parameter `email` to `identifier` and move the lookup to `resolveLoginIdentifier`, which returns the user and whether it matched by username:

1. `GetUserByEmail(identifier)`, unchanged. Email always wins, so existing accounts and clients resolve as today.
2. No match and no `@`: normalize, then `GetUserByUsername`. A value outside the grammar is a non-match, never a validation error. Any database error other than `sql.ErrNoRows` is returned.

Then the credentials:

| Resolved | Local password | Behaviour |
|---|---|---|
| by email | yes | local check only, LDAP never tried (unchanged) |
| by username | yes | local check; on a mismatch, LDAP with the typed value |
| by email | no | LDAP with the typed value (unchanged) |
| by username | no | LDAP with the typed value; only on `ErrLDAPUserNotFound`, LDAP again with `user.Email` |
| nobody | n/a | LDAP with the typed value (unchanged) |

- Row 2 is what already happens to such an identifier today: without `@` it matches no email and goes to the directory. A person whose username equals their directory uid can therefore count a mistyped password against the directory's lockout policy. That is accepted, and the comment on `Login` must say so.
- Row 4 never retries after a found entry refused the bind: one attempt must not cost two failed binds. `authenticateViaLDAP` folds every failure into `ErrInvalidCredentials`, so the retry belongs inside it, where the cause is still known.
- LDAP signs in the account of the directory entry that was bound, as today, never the account found by username. If they differ, the directory entry wins.
- **Same work for every failure.** When no local hash was verified (rows 3 to 5), run one hash of the submitted password with the active policy (`passwords.Hash`, result discarded) before LDAP. The cost matches `Verify`, and argon2 concurrency is already bounded (`argon2id.go:37`). This also closes the same gap for emails.
- One known remainder: the second directory search of row 4 takes one more round trip. It only concerns passwordless accounts with a username on a server using LDAP. Note it in the code.
- Every refusal stays `ErrInvalidCredentials`, with exactly one `recordLoginFailed` per request, carrying the typed identifier. Keep the `email` payload key: the audit readers use it. The folding key is the typed value, so one account can have two buckets; the per-org hourly ceiling still bounds them.
- The API rate limiter (`app/server.go:860`) already covers `/auth/login` per client IP; nothing to add.
- 2FA, organization preference, session creation and login audit work on the resolved user and don't change. Password reset, invitations, email verification and account deletion stay on the email.

`Handler.Login` keeps the wire field `email`. Its "required" message becomes "Email or username is required".

### 4. Setting and clearing it

`PATCH /api/v1/auth/me` takes `username`: absent or null leaves it alone, `""` clears it. In `UpdateProfile` (`service.go:2021`), in this order:

1. Validate the preferences and the username before writing anything, so a refused field never leaves the email changed.
2. The value already on the account is a no-op: no event, no attempt counted.
3. Refuse a PAT (`ErrPATForbidden`), impersonation (`ErrImpersonationForbidden`) and the demo account (`DEMO_READ_ONLY`).
4. Count the attempt with `bumpCounter`, key `username_change_count:<user uid>`, 10 per hour, else `ErrRateLimited` (429). A success does not reset the counter: otherwise alternating with a free name would probe without limit. Clearing counts no attempt.
5. `ensureUsernameAvailable`: taken when another live account has it as username, **or as its email**. Emails without `@` can exist, because the LDAP email attribute is stored as the directory returns it.
6. Write it. The unique index settles the race: `db.IsUniqueViolation` becomes `ErrUsernameAlreadyTaken` (SQLite words it `UNIQUE constraint failed: index 'users_username_idx'`, which that function matches).

With an email change in the same request, `applyEmailChange` writes name, email and username in one `UPDATE`: add `username` next to `emailChange.name`, and reset it like `req.Name` afterwards. A unique violation there can come from either index. Re-run `ensureEmailAvailable`, then `ensureUsernameAvailable`, to answer with the right error.

| Error | Answer |
|---|---|
| `ErrInvalidUsername` | 400 `VALIDATION_ERROR`, the message states the grammar |
| `ErrUsernameReserved` | 400 `VALIDATION_ERROR`, "This username is reserved" |
| `ErrUsernameAlreadyTaken` | 409 `CONFLICT`, "This username is already taken" |

No endpoint tells whether a username is free, signed in or not.

`auth.username_changed` is recorded in each organization of the user, like `recordEmailChanged` (`email_change.go:230`), with `old_username` and `new_username` (empty when unset). Register it everywhere `auth.email_changed` is: `models/event.go`, `handlers/system/service.go:249`, `handlers/incidents/service.go:2139`, `wiki/api-specification/events-catalogue.md`, `web/dash0/src/lib/event-types.ts`, `event-display.tsx` (two maps) and `events.json` in every locale.

### 5. Where it is shown

- `UserInfo.Username` (`json:"username,omitempty"`), filled in `newUserInfo` only. The literal in `membership_requests.go:204` describes someone else: leave it out, and say so in its comment.
- `AccountExportProfile` (`account_export.go:32`).
- `AdminUserRow` (`handlers/system/users.go`), and `SearchUsers` matches it in both engines.

### 6. OpenAPI and client

- `LoginRequest.email`: drop `format: email`, describe it as "Email address or username". Update the operation's summary.
- `username` on `UpdateProfileRequest`, `UserSummary`, the account export and the system user row. Document the refusals above in the `updateMe` description.
- **Regenerate `client_generated.go` in this PR**, against the usual once-per-batch rule (`wiki/conventions/generated-client.md`). The field becomes a plain `string`, so `client.go:321` compiles against only one of the two versions, and CI builds against a fresh regeneration. Drop the `openapi_types.Email` conversion there. `sp auth login` then accepts a username; update the help text of its email flag.

### 7. Dashboard

- **Sign-in form** (`login.tsx:827`): label "Email or username" and placeholder `you@acme.com or alice`, both translated (a new key; `common.email` is used elsewhere). `type="text"` with `inputMode="email"`, `autoCapitalize="none"`, `autoCorrect="off"` and `spellCheck={false}`. Keep `id`, `autoComplete`, `required` and `data-testid="login-email"`.
- Trim the value on submit: a browser trims `type="email"` by itself, but not `type="text"`.
- Forgot-password link (`login.tsx:849`) and `beginPasskeyLogin` (`login.tsx:548`): pass the value only when it contains `@`.
- **Account → Profile**: a `UsernameCard` between `ProfileCard` and `EmailCard`, as in the mockups. Current value prefilled, the allowed characters spelled out, a Save button, and an empty field removes the username. Its own messages for taken, reserved, invalid and rate limited. Read-only for the demo account and under impersonation, like `EmailCard`. Follow its `savedName` pattern, so saving another card does not wipe what is being typed. Test ids: `profile-username-card`, `profile-username`, `profile-username-save`, `profile-username-saved`, `profile-username-error`.
- `username` on the user type of `AuthContext.tsx` and in each place that maps the API user to it.
- **Server → Users**: show the username under the email when there is one.
- New keys in every directory of `web/dash0/src/locales/`, really translated (`locale-parity.test.ts`, `untranslated-values.test.ts`). Korean and Italian are in open PRs, so list the directories again when implementing.

### 8. Docs

- `web/docs/docs/configuration/authentication.md`: a "Signing in with a username" section before "Changing an email address", marked with the version that ships it. Cover the grammar, reserved names, where to set it, that password reset still needs the email, and the API call.
- Its LDAP section: how a username and a directory identifier interact, from the table in step 3.
- `wiki/api-specification/auth.md`: login and `PATCH /auth/me`.

## Tests

Each refusal needs its positive control.

- `internal/db/service_test.go`, on both engines: `GetUserByUsername` ignores case and deleted users; two live users cannot share a name, also differing by case; several users without a username coexist; set, clear, and an unrelated `UpdateUser` that leaves it alone; `SearchUsers` matches it; `AnonymizeUser` nulls it and the name can be taken again.
- `handlers/auth/username_test.go`: a table for the grammar (2, 3, 32 and 33 characters, `@`, leading and trailing punctuation, spaces, uppercase, non-ASCII such as `аlice` with a Cyrillic letter) and for reserved names, as a user and as a super admin.
- Sign-in: by username, in any case and with surrounding spaces; by email, unchanged; email wins when a username equals another account's `@`-less email; wrong password, unknown username and unknown email give the same status, code and body; each writes one `auth.login_failed` event; a username login with TOTP returns `requires2FA`; the hashing step runs when nobody matches and when the account has no password (inject the function and count calls, never measure time).
- LDAP (`ldap_fake_directory_test.go`), with `(mail=%s)` and `(uid=%s)`:
  - a passwordless user signs in by username under both filters;
  - someone who sets their own uid as username still signs in;
  - when a local user holds the username `alice`, the directory's `alice` still signs in, into her own account;
  - a refused bind is attempted once;
  - an email login with a wrong local password never contacts the directory.
- `PATCH /auth/me`: set, change, clear, no-op; 400, 409 and 429; refused for a PAT, impersonation and demo; name, email and username together; a refused username leaves the email unchanged; two concurrent requests for one name give one 200 and one 409, on PostgreSQL too; one audit event per organization.
- The membership-request admin view does not contain the username.
- Passkey begin with an existing username answers with an empty `allowCredentials`, as for an unknown one.
- CLI: `sp auth login` with a username.
- Playwright: set a username in the profile, sign out, sign in with it; the "already taken" state; clearing it; the forgot-password link carries an email but not a username. Update the specs and unit tests that select the login field by its old label or type.

PR screenshots, desktop, with `acme` data: the sign-in form before and after, Account → Profile before and after, and the "already taken" state.

## To verify

- Which path OAuth access tokens (MCP, `sp` device flow) take in `Claims.IsPAT()`. The username must follow whatever the email change does.

## Out of scope

- A username at registration, on the first-login screen, on invitations, or set by a super admin for someone else.
- Finding or mentioning people by username anywhere else.
- Any change to which account an LDAP bind signs in to (`findOrCreateLDAPUser`).

## Closing the issue

This spec closes #1751. The implementing PR body **must** carry `Closes #1751`. When the spec is archived to `specs/done/`, check that the issue is closed, and close it by hand if the merge did not:

    gh issue close 1751 --comment "Implemented by <PR or commit>; spec: <archived spec path>"
