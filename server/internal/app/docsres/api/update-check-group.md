# Update a check group

`PATCH /api/v1/orgs/{org}/check-groups/{uid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string | yes | Check group UID or slug |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `name` | string | no |  |
| `slug` | string | no |  |
| `description` | string | no |  |
| `sortOrder` | integer | no |  |
| `escalationPolicyUid` | string | no | A UID sets the group policy; an empty string clears it; omit to leave unchanged. |
| `parentUid` | string | no | Moves the group with its sub-groups: a group UID or slug puts it under that group, an empty string moves it to the top level, omit to leave unchanged. A move under itself or one of its sub-groups, or one that would exceed 3 levels, is a 400 VALIDATION_ERROR. |

## Responses

### 200

Check group updated

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string (uuid) | yes |  |
| `name` | string | yes |  |
| `slug` | string | yes |  |
| `description` | string | no |  |
| `sortOrder` | integer | yes |  |
| `parentUid` | string (uuid) | no | Parent group. Absent for a top-level group. Groups nest up to 3 levels, and anything that targets a group (filters, maintenance windows, status page sections, declared incidents, escalation policy inheritance) covers its sub-groups too. |
| `checkCount` | integer | yes | Number of checks directly in this group, sub-groups excluded. |
| `status` | string | yes | Derived, read-time rollup of the enabled checks of the group and its sub-groups, worst-of down > validating > warning > stale > up: "down" if all considered members are down, "degraded" if some (not all) are down, "validating" if none are down but at least one is validating, "warning" if none are down/validating but at least one is warning, "stale" if otherwise at least one member has no recent data (an all-stale group reads stale), "up" if at least one is up, otherwise "created" (no considered members, or only just-created ones). Never stored — recomputed on every read. One of: `created`, `up`, `down`, `validating`, `degraded`, `warning`, `stale`. |
| `memberStatusCounts` | map of integer | no | Count of enabled checks of the group and its sub-groups per status (wire status name -> count), omitting statuses with zero members. Example: `{"up":3,"down":1}`. |
| `escalationPolicyUid` | string (uuid), nullable | no | Group-level escalation policy that member checks inherit when they have no policy of their own. Null = no group policy. |
| `canEdit` | boolean | no | Whether the caller may edit the group: true for the user role and above, and for a viewer whose team has the edit right on it or on one of its parents. |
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
