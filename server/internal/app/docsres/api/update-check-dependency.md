# Update a dependency edge

`PATCH /api/v1/orgs/{org}/checks/{check}/dependencies/{uid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `check` | path | string | yes | Child check uid or slug |
| `uid` | path | string (uuid) | yes | Dependency edge uid |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `kind` | string | no | One of: `hard`, `soft`. |
| `description` | string | no |  |

## Responses

### 200

Dependency updated

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string (uuid) | yes |  |
| `parentCheck` | CheckRef | yes |  |
| `parentCheck.uid` | string (uuid) | yes |  |
| `parentCheck.slug` | string | yes |  |
| `parentCheck.name` | string | yes |  |
| `childCheck` | CheckRef | yes |  |
| `childCheck.uid` | string (uuid) | yes |  |
| `childCheck.slug` | string | yes |  |
| `childCheck.name` | string | yes |  |
| `kind` | string | yes | One of: `hard`, `soft`. |
| `description` | string | no |  |

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
