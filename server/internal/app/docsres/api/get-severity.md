# Get a severity

`GET /api/v1/orgs/{org}/severities/{uid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string | yes | Severity UID or slug |

## Responses

### 200

Severity details

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string (uuid) | yes |  |
| `slug` | string | yes |  |
| `name` | string | yes |  |
| `description` | string | no |  |
| `channels` | array of string | yes |  |
| `isDefault` | boolean | yes |  |
| `createdAt` | string (date-time) | yes |  |
| `updatedAt` | string (date-time) | yes |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
