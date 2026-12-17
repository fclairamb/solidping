# List sections of a status page

`GET /api/v1/orgs/{org}/status-pages/{statusPageUid}/sections`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `statusPageUid` | path | string | yes | Status page UID or slug |

## Responses

### 200

List of sections

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of StatusPageSection | no |  |
| `data[].uid` | string (uuid) | yes |  |
| `data[].name` | string | yes |  |
| `data[].slug` | string | yes |  |
| `data[].position` | integer | yes |  |
| `data[].settings` | StatusPageSectionSettings | no | Display settings of a section, on admin and public payloads. |
| `data[].settings.columns` | integer | yes | Number of columns the public page lays the section's rows out in. 1 when unset. Phones always show one column. |
| `data[].settings.collapsedByDefault` | boolean | yes | The public page starts the section closed, unless the section is not fully operational (it then always opens). False when unset. |
| `data[].status` | string | no | The section's own live status, computed by the server from the same inputs as the page's `overallStatus`. An empty section is `operational`. Public view payloads only. One of: `operational`, `degraded`, `partial`, `down`, `maintenance`, `unknown`. |
| `data[].statusCounts` | StatusCounts | no | Tallies the page's resources per overallStatus category. |
| `data[].statusCounts.operational` | integer | yes |  |
| `data[].statusCounts.degraded` | integer | yes |  |
| `data[].statusCounts.partial` | integer | yes | Resources an open incident declares in partial outage. |
| `data[].statusCounts.down` | integer | yes |  |
| `data[].statusCounts.maintenance` | integer | yes |  |
| `data[].statusCounts.unknown` | integer | yes |  |
| `data[].selector` | object | no | The section's dynamic-membership rule, absent on a hand-curated section. Returned on AUTHENTICATED responses only — the public page payload omits it, since a selector spells out the organization's internal label taxonomy. |
| `data[].selector.all` | boolean | no | Select every non-internal check in the organization. |
| `data[].selector.labels` | map of string | no | Select checks carrying ALL of these exact key=value labels (AND). Values are exact — there is no existence-only ("*") matching. |
| `data[].selector.checkGroupUid` | string | no | Select every check in one check group. Accepts the group's UID or slug on input; stored and returned as the canonical UID, scoped to the status page's organization. A group in another organization or a deleted group is rejected with VALIDATION_ERROR. |
| `data[].selectorMatchTotal` | integer | no | How many checks the selector matches in total. Authenticated responses only. |
| `data[].selectorTruncated` | boolean | no | True when the match count exceeds the per-section cap (200) and the section is therefore showing a stable alphabetical prefix. Authenticated responses only. |
| `data[].selectorGroupMissing` | boolean | no | True when a group-based selector (`checkGroupUid`) points to a check group that no longer exists in this organization (deleted). The section's managed resources are removed and the section renders empty until the operator picks another rule. Authenticated responses only. |
| `data[].resources` | array of StatusPageResource | no |  |
| `data[].resources[].uid` | string (uuid) | yes |  |
| `data[].resources[].checkUid` | string (uuid) | no | Set when the resource targets an individual check. |
| `data[].resources[].checkGroupUid` | string (uuid) | no | Set when the resource targets a check group. |
| `data[].resources[].selector` | ResourceSelector | no | Membership rule of an aggregate status page component (issue #1273). Exactly one of `labels` (every non-internal check carrying ALL these exact key=value labels) or `checkUids` (checks picked by hand, UIDs or slugs on input, stored as UIDs). Membership is materialized by the server when checks or the page change, never computed while rendering. Above 200 matches, the first 200 by name are members. A check can feed any number of aggregates while staying in one group. Unknown keys are a VALIDATION_ERROR. AUTHENTICATED responses only. |
| `data[].resources[].selector.labels` | map of string | no | Example: `{"tier":"core"}`. |
| `data[].resources[].selector.checkUids` | array of string | no |  |
| `data[].resources[].memberCount` | integer | no | Aggregate only, AUTHENTICATED responses only: how many checks the aggregate currently rolls up. |
| `data[].resources[].selectorMatchTotal` | integer | no | Aggregate only, AUTHENTICATED responses only: how many checks match the selector before the 200-member cap. |
| `data[].resources[].selectorTruncated` | boolean | no | Aggregate only, AUTHENTICATED responses only: true when more than 200 checks match, and only the first 200 by name are members. |
| `data[].resources[].selectorMissingCheckUids` | array of string | no | Aggregate only, AUTHENTICATED responses only: hand-picked checks that no longer exist (deleted). They stay in the stored list and are not members. |
| `data[].resources[].publicName` | string | no | Display name. Required for an aggregate, which has no check or group name to fall back on. |
| `data[].resources[].explanation` | string | no |  |
| `data[].resources[].autoPublish` | boolean, nullable | no | Per-resource auto-publish override. ABSENT/null means "inherit the page setting", which is NOT the same as an explicit false — a page can therefore be flipped on or off without rewriting every resource's intent. |
| `data[].resources[].managedBySelector` | boolean | no | True when the row was materialized by the section's selector and is owned by it (spec 2026-08-29-11). Deleting it, re-targeting it, writing its `position`, or reordering it away from the arrangement the reconciler maintains all answer `409 CONFLICT` — those edits would be undone on the next reconcile, and a write that reports success and then silently reverts is worse than a refusal. Change the selector instead, or add the check manually (which always wins, and takes over the managed row in place). Its `publicName`, `explanation` and `autoPublish` stay editable — the reconciler never touches them. Manual resources in the same section remain freely deletable and reorderable. Absent means a normal manual resource. AUTHENTICATED responses only — the public payload omits it, because a materialized component renders exactly like a manual one and how it got there is operator context. |
| `data[].resources[].position` | integer | yes |  |
| `data[].resources[].impact` | string | no | Impact level an incident declares on a status page component, worst last. While the incident is open, a declared level replaces the component's live status on the public page and in the page rollup (`degraded_performance` → degraded, `partial_outage` → partial, `major_outage` → down). Uptime numbers never change: they keep reading probe results. `operational` removes the component from the incident. One of: `operational`, `degraded_performance`, `partial_outage`, `major_outage`. |
| `data[].resources[].createdAt` | string (date-time) | no |  |
| `data[].createdAt` | string (date-time) | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
