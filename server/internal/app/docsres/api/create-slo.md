# Create a service-level objective

`POST /api/v1/orgs/{org}/slos`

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
| `slug` | string | no | URL-safe identifier; derived from the name when omitted. |
| `checkUid` | string, nullable | no |  |
| `checkGroupUid` | string, nullable | no |  |
| `targetPct` | number (double) | no | 0 < value <= 100 (default 99.9) |
| `timezone` | string | no |  |
| `excludeMaintenance` | boolean | no |  |
| `enabled` | boolean | no |  |

## Responses

### 201

Objective created

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string | no |  |
| `name` | string | no |  |
| `slug` | string | no |  |
| `checkUid` | string | no | Set when the objective is scoped to one check. |
| `checkGroupUid` | string | no | Set when the objective is scoped to one check group. |
| `checkName` | string | no |  |
| `checkGroupName` | string | no |  |
| `targetPct` | number (double) | no |  |
| `timezone` | string | no | IANA zone the calendar month is resolved in. |
| `excludeMaintenance` | boolean | no |  |
| `enabled` | boolean | no |  |
| `burning` | boolean | no | True while at least one burn-rate alert policy on this objective has an open incident. Derived from the incident rows, never stored. |
| `createdAt` | string (date-time) | no |  |
| `updatedAt` | string (date-time) | no |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 402

The organization's maxSlos entitlement is exhausted

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 409

Slug already in use
