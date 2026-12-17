# Update an escalation policy

`PATCH /api/v1/orgs/{org}/escalation-policies/{uid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | Escalation policy UID |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `name` | string | no |  |
| `description` | string | no |  |
| `repeatMax` | integer | no |  |
| `repeatAfterSeconds` | integer | no |  |
| `steps` | array of EscalationStepInput | no |  |
| `steps[].delaySeconds` | integer | yes |  |
| `steps[].targets` | array of EscalationTargetInput | no |  |
| `steps[].targets[].type` | string | yes | One of: user, schedule, connection, all_admins. |
| `steps[].targets[].targetUid` | string | no |  |

## Responses

### 200

Escalation policy updated

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string (uuid) | yes |  |
| `name` | string | yes |  |
| `description` | string | no |  |
| `repeatMax` | integer | yes |  |
| `repeatAfterSeconds` | integer | no |  |
| `steps` | array of EscalationStep | no |  |
| `steps[].uid` | string (uuid) | yes |  |
| `steps[].position` | integer | yes |  |
| `steps[].delaySeconds` | integer | yes |  |
| `steps[].targets` | array of EscalationTarget | no |  |
| `steps[].targets[].uid` | string (uuid) | yes |  |
| `steps[].targets[].type` | string | yes | One of: user, schedule, connection, all_admins. |
| `steps[].targets[].targetUid` | string | no |  |
| `steps[].targets[].position` | integer | yes |  |
| `stepCount` | integer | no | Number of steps in the policy. A value of 0 marks a "silent" policy (the null-object convention — pages nobody). Always present, including on the light list response where steps are omitted. |
| `usageCheckCount` | integer | no | Checks directly referencing this policy. Present only on the list response (drives the delete-guard confirmation). |
| `usageGroupCount` | integer | no | Check groups directly referencing this policy. Present only on the list response. |
| `createdAt` | string (date-time) | yes |  |
| `updatedAt` | string (date-time) | yes |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
