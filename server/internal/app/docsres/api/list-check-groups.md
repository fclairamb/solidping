# List check groups

`GET /api/v1/orgs/{org}/check-groups`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Responses

### 200

List of check groups

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of CheckGroup | no |  |
| `data[].uid` | string (uuid) | yes |  |
| `data[].name` | string | yes |  |
| `data[].slug` | string | yes |  |
| `data[].description` | string | no |  |
| `data[].sortOrder` | integer | yes |  |
| `data[].parentUid` | string (uuid) | no | Parent group. Absent for a top-level group. Groups nest up to 3 levels, and anything that targets a group (filters, maintenance windows, status page sections, declared incidents, escalation policy inheritance) covers its sub-groups too. |
| `data[].checkCount` | integer | yes | Number of checks directly in this group, sub-groups excluded. |
| `data[].status` | string | yes | Derived, read-time rollup of the enabled checks of the group and its sub-groups, worst-of down > validating > warning > stale > up: "down" if all considered members are down, "degraded" if some (not all) are down, "validating" if none are down but at least one is validating, "warning" if none are down/validating but at least one is warning, "stale" if otherwise at least one member has no recent data (an all-stale group reads stale), "up" if at least one is up, otherwise "created" (no considered members, or only just-created ones). Never stored — recomputed on every read. One of: `created`, `up`, `down`, `validating`, `degraded`, `warning`, `stale`. |
| `data[].memberStatusCounts` | map of integer | no | Count of enabled checks of the group and its sub-groups per status (wire status name -> count), omitting statuses with zero members. Example: `{"up":3,"down":1}`. |
| `data[].escalationPolicyUid` | string (uuid), nullable | no | Group-level escalation policy that member checks inherit when they have no policy of their own. Null = no group policy. |
| `data[].canEdit` | boolean | no | Whether the caller may edit the group: true for the user role and above, and for a viewer whose team has the edit right on it or on one of its parents. |
| `data[].createdAt` | string (date-time) | yes |  |
| `data[].updatedAt` | string (date-time) | yes |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
