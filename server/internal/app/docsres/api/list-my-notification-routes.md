# List the caller's notification routes

`GET /api/v1/orgs/{org}/users/me/notification-routes`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Responses

### 200

List of notification routes

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of NotificationRoute | no |  |
| `data[].uid` | string | yes |  |
| `data[].enabled` | boolean | yes |  |
| `data[].position` | integer | yes |  |
| `data[].contact` | NotificationContact | yes |  |
| `data[].contact.uid` | string | yes |  |
| `data[].contact.type` | string | yes |  |
| `data[].contact.value` | string | yes |  |
| `data[].contact.label` | string | yes |  |
| `data[].contact.verifiedAt` | string (date-time) | no |  |
| `data[].createdAt` | string (date-time) | yes |  |
| `slackSuggestion` | NotificationSlackSuggestion | no |  |
| `slackSuggestion.slackUserId` | string | no |  |
| `slackSuggestion.workspaceName` | string | no |  |
| `slackSuggestion.channelUid` | string | no |  |
| `paging` | NotificationPagingCoverage | no | Whether an escalation policy ever pages the caller in this organization. Personal methods (Telegram, WhatsApp, SMS, DMs) only fire through one. |
| `paging.coveredBy` | string | yes | org_default when the org default policy pages the caller, some_checks when only policies assigned to some checks or groups do, none otherwise. One of: `org_default`, `some_checks`, `none`. |
| `paging.policyCount` | integer | yes | Number of live escalation policies in the organization. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
