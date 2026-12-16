# Create Personal Access Token for organization

`POST /api/v1/orgs/{org}/tokens`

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
| `expiresAt` | string (date-time) | no |  |

## Responses

### 201

Token created

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `token` | string | no |  |
| `name` | string | no |  |
| `createdAt` | string (date-time) | no |  |
| `expiresAt` | string (date-time) | no |  |
