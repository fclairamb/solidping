# List escalation policies

`GET /api/v1/orgs/{org}/escalation-policies`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Responses

### 200

List of escalation policies

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of EscalationPolicy | no |  |
| `data[].uid` | string (uuid) | yes |  |
| `data[].name` | string | yes |  |
| `data[].description` | string | no |  |
| `data[].repeatMax` | integer | yes |  |
| `data[].repeatAfterSeconds` | integer | no |  |
| `data[].steps` | array of EscalationStep | no |  |
| `data[].steps[].uid` | string (uuid) | yes |  |
| `data[].steps[].position` | integer | yes |  |
| `data[].steps[].delaySeconds` | integer | yes |  |
| `data[].steps[].targets` | array of EscalationTarget | no |  |
| `data[].steps[].targets[].uid` | string (uuid) | yes |  |
| `data[].steps[].targets[].type` | string | yes | One of: user, schedule, connection, all_admins. |
| `data[].steps[].targets[].targetUid` | string | no |  |
| `data[].steps[].targets[].position` | integer | yes |  |
| `data[].stepCount` | integer | no | Number of steps in the policy. A value of 0 marks a "silent" policy (the null-object convention — pages nobody). Always present, including on the light list response where steps are omitted. |
| `data[].usageCheckCount` | integer | no | Checks directly referencing this policy. Present only on the list response (drives the delete-guard confirmation). |
| `data[].usageGroupCount` | integer | no | Check groups directly referencing this policy. Present only on the list response. |
| `data[].createdAt` | string (date-time) | yes |  |
| `data[].updatedAt` | string (date-time) | yes |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
