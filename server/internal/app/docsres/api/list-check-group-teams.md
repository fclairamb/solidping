# List the teams with a right on a check group

`GET /api/v1/orgs/{org}/check-groups/{uid}/teams`

The teams linked to the group, then the ones it inherits from its parents, nearest first. A team with the edit right on a group edits it, its sub-groups and their checks. Readable by every member.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string | yes | Check group UID or slug |

## Responses

### 200

Teams of the check group

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of CheckGroupTeam | yes |  |
| `data[].teamUid` | string (uuid) | yes |  |
| `data[].teamSlug` | string | yes |  |
| `data[].teamName` | string | yes |  |
| `data[].access` | string | yes | One of: `view`, `edit`. |
| `data[].inheritedFrom` | object | no | The parent group the right comes from. Absent for a team linked to this group. |
| `data[].inheritedFrom.uid` | string (uuid) | no |  |
| `data[].inheritedFrom.slug` | string | no |  |
| `data[].inheritedFrom.name` | string | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
