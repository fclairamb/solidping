# Give a team a right on an entity

`PUT /api/v1/orgs/{org}/teams/{team}/links`

Creates the link, or changes the right of the existing one. Today the entity is a check group (UID or slug). The edit right lets members of the team edit the group, its sub-groups and their checks, on top of their role: a link only adds rights. The view right changes nothing until the guest role exists. Admin only.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `team` | path | string | yes | Team UID or slug |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `entityType` | string | yes | One of: `check_group`. |
| `entityUid` | string | yes | UID or slug of the entity. |
| `access` | string | yes | One of: `view`, `edit`. |

## Responses

### 200

Team with its links

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string (uuid) | yes |  |
| `slug` | string | yes |  |
| `name` | string | yes |  |
| `description` | string | no |  |
| `members` | array of TeamMember | yes |  |
| `members[].userUid` | string (uuid) | yes |  |
| `members[].email` | string | yes |  |
| `members[].name` | string | no |  |
| `members[].createdAt` | string (date-time) | yes |  |
| `links` | array of TeamLink | yes |  |
| `links[].uid` | string (uuid) | yes |  |
| `links[].entityType` | string | yes | One of: `check_group`. |
| `links[].entityUid` | string (uuid) | yes |  |
| `links[].entityName` | string | no |  |
| `links[].entitySlug` | string | no |  |
| `links[].access` | string | yes | One of: `view`, `edit`. |
| `links[].createdAt` | string (date-time) | yes |  |
| `links[].updatedAt` | string (date-time) | yes |  |
| `createdAt` | string (date-time) | yes |  |
| `updatedAt` | string (date-time) | yes |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 422

Validation error

Body: an `Error` object (`title`, `code`, `detail`).
