# Unlock a password-protected status page

`POST /api/v1/status-pages/{org}/{slug}/unlock`

Verifies the page password and, on success, sets the unlock cookie every gated public read then requires.

The cookie is HOST-ONLY (no Domain attribute), HttpOnly, SameSite=Lax, Secure when the request arrived over TLS, and lasts 12 hours. Host-only is what makes it work on a customer's own domain without ever minting a cookie for solidping.io. It is signed with a key derived from the stored password hash, so changing or clearing the password invalidates every outstanding unlock immediately.

Attempts are rate limited per (client IP, page).

## Authentication

None, public endpoint.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `slug` | path | string | yes | Status page slug |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `password` | string | yes | The page password, as given to the visitor by the operator. |

## Responses

### 204

Unlocked. The response carries Set-Cookie: sp_unlock_<pageUid>.

### 401

Incorrect password. Same STATUS_PAGE_LOCKED code the gated reads use, so a client can keep the visitor on the unlock form with one branch.

Body: an `Error` object (`title`, `code`, `detail`).

### 404

No live, password-protected page under this slug. A public page answers 404 here too — telling a caller "this page exists but needs no password" would be a needless disclosure.

Body: an `Error` object (`title`, `code`, `detail`).

### 422

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 429

Too many requests

Body: an `Error` object (`title`, `code`, `detail`).
