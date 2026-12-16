# Create an override on an on-call schedule

`POST /api/v1/orgs/{org}/on-call-schedules/{uid}/overrides`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | On-call schedule UID |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `userUid` | string (uuid) | yes |  |
| `startAt` | string (date-time) | yes |  |
| `endAt` | string (date-time) | yes |  |
| `reason` | string | no |  |

## Responses

### 201

Override created

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `UID` | string (uuid) | yes |  |
| `ScheduleUID` | string (uuid) | yes |  |
| `UserUID` | string (uuid) | yes |  |
| `StartAt` | string (date-time) | yes |  |
| `EndAt` | string (date-time) | yes |  |
| `Reason` | string, nullable | no |  |
| `CreatedByUID` | string (uuid), nullable | no |  |
| `CreatedAt` | string (date-time) | yes |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
