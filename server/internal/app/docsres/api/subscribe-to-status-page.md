# Subscribe an email address to a status page

`POST /api/v1/orgs/{org}/status-pages/{statusPageUid}/subscribers`

PUBLIC, unauthenticated. Double opt-in: a confirmation email is sent and nothing is delivered until its link is followed, which is the primary anti-abuse control.

Email is the ONLY channel available here. A `channel` of anything else is refused — a visitor pasting a webhook URL has no verification story, and the URL is itself a credential. Webhook and Slack deliveries are registered by an operator through POST .../subscribers/endpoints instead.

## Authentication

None, public endpoint.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `statusPageUid` | path | string | yes | Status page UID or slug |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `email` | string (email) | yes |  |
| `channel` | string | no | Accepted only so a client asking for a non-email channel gets a clear refusal. Public self-serve is email-only. One of: `email`. |
| `scope` | string | no | One of: `page`, `incident`. |
| `incidentUid` | string (uuid) | no | Required when scope is "incident". |

## Responses

### 202

Accepted. A confirmation email has been sent; nothing is deliverable until it is confirmed.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | object | no |  |
| `data.status` | string | no | Example: `"pending_confirmation"`. |

### 401

The status page is password protected and the request carried no valid unlock cookie. The error `code` is `STATUS_PAGE_LOCKED`, deliberately distinct from a generic UNAUTHORIZED: it means "unlock me", not "log in" — public status pages have no accounts. Obtain the cookie from POST /api/v1/status-pages/{org}/{slug}/unlock and replay it.

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 422

Validation error

Body: an `Error` object (`title`, `code`, `detail`).
