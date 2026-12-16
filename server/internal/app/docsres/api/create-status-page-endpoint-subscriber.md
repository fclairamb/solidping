# Register a webhook or Slack delivery for a status page

`POST /api/v1/orgs/{org}/status-pages/{statusPageUid}/subscribers/endpoints`

AUTHENTICATED, operator-side. Creates a subscription that delivers to a URL rather than a mailbox, already confirmed — the operator registering their own endpoint IS the verification.

The URL must be https and must not resolve to a loopback or private host; a `slack` subscription must point at hooks.slack.com. It is stored ENCRYPTED and never returned: list responses carry only a masked `endpoint` hint.

Webhook deliveries are signed with HMAC-SHA256 over `<timestamp>.POST.<path>.<sha256 of the raw body, hex>`, carried in X-SP-Signature / X-SP-Timestamp / X-SP-Key-Id. The signing secret is returned by THIS CALL ONLY (`data.signingSecret`) and never again — a receiver that loses it needs the subscription re-created.

The path is deliberately distinct from `.../subscribers`, which is the public email-only route: the two cannot share a pattern on the router.

## Authentication

`Authorization: Bearer <token>`.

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
| `channel` | string | yes | One of: `webhook`, `slack`. |
| `url` | string (uri) | yes | https only, and never a loopback/private host. A "slack" subscription must point at hooks.slack.com. |
| `signingSecret` | string | no | Optional. Supply your own when the receiver already verifies a known secret; omit it and one is generated. WRITE-ONLY — it is echoed once in the create response and never readable again. |
| `scope` | string | no | One of: `page`, `incident`. |
| `incidentUid` | string (uuid) | no |  |

## Responses

### 201

The subscription, plus the signing secret — shown once, here.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | StatusPageEndpointSubscriber | no |  |
| `data.uid` | string (uuid) | yes |  |
| `data.email` | string | no | Absent for a webhook/Slack subscription. |
| `data.channel` | string | yes | One of: `email`, `webhook`, `slack`. |
| `data.endpoint` | string | no | MASKED delivery URL, endpoint channels only. The real URL is stored encrypted and is never returned — an incoming-webhook URL is a credential, so a list endpoint that echoed it would turn every read into a credential disclosure. |
| `data.failureCount` | integer | no | Consecutive delivery failures; reset by a success. |
| `data.disabled` | boolean | no | True once repeated delivery failures tripped the circuit breaker. A `statuspage.subscriber.disabled` event records why. |
| `data.scope` | string | yes | Subscription scope ("page" or "incident") |
| `data.incidentUid` | string (uuid) | no |  |
| `data.confirmed` | boolean | yes |  |
| `data.createdAt` | string | yes |  |
| `data.signingSecret` | string | yes | Returned EXACTLY ONCE, on creation. It is stored encrypted and never appears on any other response, so copy it now: without it the HMAC on every delivery is unverifiable. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 422

Validation error

Body: an `Error` object (`title`, `code`, `detail`).
