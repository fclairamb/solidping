# Add a dependency edge to a check

`POST /api/v1/orgs/{org}/checks/{check}/dependencies`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `check` | path | string | yes | Child check uid or slug |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `parentCheckUid` | string | yes | UID or slug of the parent check. |
| `kind` | string | yes | One of: `hard`, `soft`. |
| `description` | string | no |  |

## Responses

### 201

Dependency created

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

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 409

Dependency already exists

Body: an `Error` object (`title`, `code`, `detail`).
