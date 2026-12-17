# List resources of a section

`GET /api/v1/orgs/{org}/status-pages/{statusPageUid}/sections/{sectionUid}/resources`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `statusPageUid` | path | string | yes | Status page UID or slug |
| `sectionUid` | path | string | yes | Section UID or slug |

## Responses

### 200

List of resources

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of StatusPageResource | no |  |
| `data[].uid` | string (uuid) | yes |  |
| `data[].checkUid` | string (uuid) | no | Set when the resource targets an individual check. |
| `data[].checkGroupUid` | string (uuid) | no | Set when the resource targets a check group. |
| `data[].selector` | ResourceSelector | no | Membership rule of an aggregate status page component (issue #1273). Exactly one of `labels` (every non-internal check carrying ALL these exact key=value labels) or `checkUids` (checks picked by hand, UIDs or slugs on input, stored as UIDs). Membership is materialized by the server when checks or the page change, never computed while rendering. Above 200 matches, the first 200 by name are members. A check can feed any number of aggregates while staying in one group. Unknown keys are a VALIDATION_ERROR. AUTHENTICATED responses only. |
| `data[].selector.labels` | map of string | no | Example: `{"tier":"core"}`. |
| `data[].selector.checkUids` | array of string | no |  |
| `data[].memberCount` | integer | no | Aggregate only, AUTHENTICATED responses only: how many checks the aggregate currently rolls up. |
| `data[].selectorMatchTotal` | integer | no | Aggregate only, AUTHENTICATED responses only: how many checks match the selector before the 200-member cap. |
| `data[].selectorTruncated` | boolean | no | Aggregate only, AUTHENTICATED responses only: true when more than 200 checks match, and only the first 200 by name are members. |
| `data[].selectorMissingCheckUids` | array of string | no | Aggregate only, AUTHENTICATED responses only: hand-picked checks that no longer exist (deleted). They stay in the stored list and are not members. |
| `data[].publicName` | string | no | Display name. Required for an aggregate, which has no check or group name to fall back on. |
| `data[].explanation` | string | no |  |
| `data[].autoPublish` | boolean, nullable | no | Per-resource auto-publish override. ABSENT/null means "inherit the page setting", which is NOT the same as an explicit false — a page can therefore be flipped on or off without rewriting every resource's intent. |
| `data[].managedBySelector` | boolean | no | True when the row was materialized by the section's selector and is owned by it (spec 2026-08-29-11). Deleting it, re-targeting it, writing its `position`, or reordering it away from the arrangement the reconciler maintains all answer `409 CONFLICT` — those edits would be undone on the next reconcile, and a write that reports success and then silently reverts is worse than a refusal. Change the selector instead, or add the check manually (which always wins, and takes over the managed row in place). Its `publicName`, `explanation` and `autoPublish` stay editable — the reconciler never touches them. Manual resources in the same section remain freely deletable and reorderable. Absent means a normal manual resource. AUTHENTICATED responses only — the public payload omits it, because a materialized component renders exactly like a manual one and how it got there is operator context. |
| `data[].position` | integer | yes |  |
| `data[].impact` | string | no | Impact level an incident declares on a status page component, worst last. While the incident is open, a declared level replaces the component's live status on the public page and in the page rollup (`degraded_performance` → degraded, `partial_outage` → partial, `major_outage` → down). Uptime numbers never change: they keep reading probe results. `operational` removes the component from the incident. One of: `operational`, `degraded_performance`, `partial_outage`, `major_outage`. |
| `data[].createdAt` | string (date-time) | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
