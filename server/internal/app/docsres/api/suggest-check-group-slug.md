# Preview the slug a new check group would get

`POST /api/v1/orgs/{org}/check-groups/slug-suggestion`

Answers the slug a check group created with this name and no slug would get
right now, including the numeric suffix when the derived slug is taken. A
preview only: another create can take that slug first.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `name` | string | yes |  |

## Responses

### 200

The suggested slug

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `slug` | string | yes | The slug a create with this name and no slug would store now. |
| `base` | string | yes | The slug derived from the name, before any numeric suffix. |
| `taken` | boolean | yes | True when base is already used, so slug carries a suffix. |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
