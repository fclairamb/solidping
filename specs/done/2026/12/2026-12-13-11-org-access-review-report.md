---
model: sonnet
effort: high
pr: access-controls
automerge: false
---

# Give org admins an access review report (members, sign-in methods, 2FA, tokens) with CSV export

Issue: fclairamb/solidping#1433 (part B). Depends on `2026-12-13-10-org-require-two-factor.md` for
`auth.HasSecondFactor`; implement it first.

## Problem

ISO 27001 Annex A 5.18 asks for periodic access reviews: "show me your last access review". SolidPing has no
screen or export listing members with role, how they sign in, 2FA status, last sign-in and the API tokens they
hold. `GET /orgs/:org/members` (`server/internal/handlers/members/handler.go:36`) returns members, not this
security view, and nothing records that a review happened.

## Proposal

### API
1. `GET /api/v1/orgs/:org/access-review`, owner/admin only (register it in an admin group in
   `server/internal/app/server.go`, next to the members routes). New handler/service in
   `server/internal/handlers/accessreview/` (handler.go, service.go), following the `members` package layout.
2. Response `{ "data": [row...], "lastReview": { "completedAt", "completedBy": {uid, email} } | null,
   "generatedAt" }`. One row per active (non-deleted) member:
   - `userUid`, `email`, `name`, `role` (`OrganizationMember.Role`, `auth.go:379`), `roleSource`
   - `signInMethods`: list among `password`, `passkey`, `google`, `github`, `gitlab`, `microsoft`, `discord`,
     `oidc`, `saml`, `ldap` (only the ones the account can actually use; reuse `authMethods()` /
     `federatedAuthMethods()` in `server/internal/handlers/auth/audit.go:210-256` for the vocabulary)
   - `twoFactor`: `{ "enabled": bool, "totp": bool, "passkeys": int }` (`enabled` from `auth.HasSecondFactor`)
   - `joinedAt` (member `JoinedAt`, falling back to `CreatedAt`), `userCreatedAt`
   - `lastSignInAt` (see To verify), `lastActiveAt`
   - `tokens`: `{ "active": int, "lastUsedAt": time|null }` counting `UserToken` rows (`auth.go:455`) of the
     personal-access-token type for this org that are not deleted and not expired
   - `oauthGrants`: `{ "active": int, "lastUsedAt": time|null }` (OAuth/MCP grants for this org)
   - `invitedBy` (`{uid, email}` or null)
   Sorted by email. One query per table, joined in Go (no N+1).
3. CSV: same endpoint with `?format=csv` returns `text/csv; charset=utf-8`,
   `Content-Disposition: attachment; filename="access-review-<org>-<YYYY-MM-DD>.csv"`. Columns: email, name, role,
   sign_in_methods (`;`-joined), two_factor (yes/no), totp, passkeys, joined_at, last_sign_in_at, last_active_at,
   active_tokens, tokens_last_used_at, active_oauth_grants, oauth_last_used_at, invited_by. RFC 3339 UTC times.
   Neutralise spreadsheet formula injection: prefix a cell starting with `=`, `+`, `-`, `@` with `'`.
   Use `encoding/csv`.
4. `POST /api/v1/orgs/:org/access-review/complete`, owner/admin only, body `{ "note": string (optional, max 2000) }`.
   Records an audit event via `audit.Record` (new type `org.access_review.completed` in
   `server/internal/db/models/event.go`) with payload `{ reviewerUid, memberCount, membersWithoutTwoFactor,
   activeTokens, note }`. Returns `201` with the new `lastReview`. `lastReview` in step 2 is read from the latest
   such event, so no new table is needed.
5. Every read of the report also records nothing (reads are not audit events); only `complete` does.

### dash0
6. New route `web/dash0/src/routes/orgs/$org/organization.access-review.tsx`, linked from
   `organization.members.tsx` ("Access review" button, `data-testid="access-review-link"`) and from the org
   sidebar for admins. Non-admins get "Permission Denied" on 403 (never a redirect).
7. Content: a "Last review: <date> by <email>" line (or "Never reviewed"), summary counts (members, without 2FA,
   active tokens), then the table with a row per member (`data-testid="access-review-row"`), 2FA shown as a badge
   (red when missing), tokens column linking to nothing (tokens are the member's own). On mobile the table becomes
   stacked cards.
8. Buttons: "Export CSV" (`data-testid="access-review-export-csv"`, downloads `?format=csv`) and "Mark review done"
   (`data-testid="access-review-complete"`) opening a confirm dialog with an optional note
   (`data-testid="access-review-note"`). After success the "Last review" line updates.
9. Reuse primitives from the design reference page (Table, Badge, Button, Dialog). Add any missing one there.

### Docs
10. New docs page `web/docs/docs/security/access-review.md` (or next to the members docs, wherever org admin
    pages live): what the report contains, CSV columns, "mark review done" as audit evidence, how it pairs with the
    2FA requirement. `openapi.yaml`: both endpoints and the row schema. `CHANGELOG.md` entry.

## Tests
- `server/internal/handlers/accessreview/service_test.go` (SQLite, table-driven):
  - two members, one with TOTP, one with a passkey only, one with nothing: `twoFactor` is right for each.
  - token counting: active PAT counted; expired, deleted, other-org and other-user tokens not counted;
    `lastUsedAt` is the max `LastActiveAt`.
  - removed (deleted) members are not listed.
  - `signInMethods` lists `password` for a password user and the provider for an SSO-only user.
  - `lastReview` is null with no event and reflects the latest `complete` call after two calls.
- Handler tests: admin 200; `user` and `viewer` roles 403; another org's admin 403/404; CSV has the header row,
  one line per member, the right content type and filename; a name starting with `=` is exported as `'=...`.
- `complete`: records exactly one `org.access_review.completed` event with the counts; note over 2000 chars gives
  `400 VALIDATION_ERROR`; non-admin 403.
- `web/dash0/e2e/access-review.spec.ts`: admin opens the page from members, sees a row per member, exports CSV
  (download event, filename), marks the review done, sees "Last review" updated; a `user` sees Permission Denied.

## To verify
- What "last sign-in" can be read from today: `User.LastActiveAt` (`auth.go:121`), member/token `LastActiveAt`
  (`auth.go:464`), or the `recordLoginSucceeded` events (`handlers/auth/audit.go:132`). Prefer a stored column; if
  only events exist, take the latest login event per user for this org in one query.
- How linked sign-in providers are stored per user (a providers/identities table in `dbcontract/identity.go`?).
- The token `Type` value for PATs and where OAuth/MCP grants are stored (`server/internal/oauth/`).
- The org sidebar component that lists org admin pages.
