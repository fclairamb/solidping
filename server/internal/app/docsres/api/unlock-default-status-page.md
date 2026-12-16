# Unlock an organization's password-protected default status page

`POST /api/v1/status-pages/{org}/unlock`

Same as POST /api/v1/status-pages/{org}/{slug}/unlock, resolved to the organization's default page — the form a client reaching a default page through /s/{org} can use, having no slug to send.

## Authentication

None, public endpoint.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `password` | string | yes | The page password, as given to the visitor by the operator. |

## Responses

### 204

Unlocked. The response carries the unlock cookie.

### 401

Incorrect password (code STATUS_PAGE_LOCKED).

Body: an `Error` object (`title`, `code`, `detail`).

### 404

No live, password-protected default page.

Body: an `Error` object (`title`, `code`, `detail`).

### 422

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 429

Too many requests

Body: an `Error` object (`title`, `code`, `detail`).
