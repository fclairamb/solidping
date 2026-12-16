# List teams

`GET /api/v1/orgs/{org}/teams`

The teams of the organization, with their members and their rights. Admin only.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Responses

### 200

Teams

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of Team | yes |  |
| `data[].uid` | string (uuid) | yes |  |
| `data[].slug` | string | yes |  |
| `data[].name` | string | yes |  |
| `data[].description` | string | no |  |
| `data[].members` | array of TeamMember | yes |  |
| `data[].members[].userUid` | string (uuid) | yes |  |
| `data[].members[].email` | string | yes |  |
| `data[].members[].name` | string | no |  |
| `data[].members[].createdAt` | string (date-time) | yes |  |
| `data[].links` | array of TeamLink | yes |  |
| `data[].links[].uid` | string (uuid) | yes |  |
| `data[].links[].entityType` | string | yes | One of: `check_group`. |
| `data[].links[].entityUid` | string (uuid) | yes |  |
| `data[].links[].entityName` | string | no |  |
| `data[].links[].entitySlug` | string | no |  |
| `data[].links[].access` | string | yes | One of: `view`, `edit`. |
| `data[].links[].createdAt` | string (date-time) | yes |  |
| `data[].links[].updatedAt` | string (date-time) | yes |  |
| `data[].createdAt` | string (date-time) | yes |  |
| `data[].updatedAt` | string (date-time) | yes |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
