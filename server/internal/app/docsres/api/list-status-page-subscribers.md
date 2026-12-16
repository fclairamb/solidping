# List subscribers of a status page

`GET /api/v1/orgs/{org}/status-pages/{statusPageUid}/subscribers`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `statusPageUid` | path | string | yes | Status page UID or slug |

## Responses

### 200

List of subscribers

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of StatusPageSubscriber | no |  |
| `data[].uid` | string (uuid) | yes |  |
| `data[].email` | string | no | Absent for a webhook/Slack subscription. |
| `data[].channel` | string | yes | One of: `email`, `webhook`, `slack`. |
| `data[].endpoint` | string | no | MASKED delivery URL, endpoint channels only. The real URL is stored encrypted and is never returned — an incoming-webhook URL is a credential, so a list endpoint that echoed it would turn every read into a credential disclosure. |
| `data[].failureCount` | integer | no | Consecutive delivery failures; reset by a success. |
| `data[].disabled` | boolean | no | True once repeated delivery failures tripped the circuit breaker. A `statuspage.subscriber.disabled` event records why. |
| `data[].scope` | string | yes | Subscription scope ("page" or "incident") |
| `data[].incidentUid` | string (uuid) | no |  |
| `data[].confirmed` | boolean | yes |  |
| `data[].createdAt` | string | yes |  |
| `meta` | object | no |  |
| `meta.count` | integer | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
