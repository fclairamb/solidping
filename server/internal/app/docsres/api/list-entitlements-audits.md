# List entitlement change audits

`GET /api/v1/orgs/{org}/entitlements/audits`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `limit` | query | integer | no | Maximum results (1-200, default 50) |

## Responses

### 200

Entitlement audit entries

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of EntitlementsAudit | no |  |
| `data[].uid` | string | yes |  |
| `data[].organizationUid` | string | yes |  |
| `data[].source` | string | yes |  |
| `data[].actor` | string | yes |  |
| `data[].beforeSnapshot` | object, nullable | no |  |
| `data[].afterSnapshot` | object | yes |  |
| `data[].reason` | string, nullable | no |  |
| `data[].createdAt` | string (date-time) | yes |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
