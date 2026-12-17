# Create an on-call schedule

`POST /api/v1/orgs/{org}/on-call-schedules`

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
| `description` | string | no |  |
| `timezone` | string | yes |  |
| `rotationType` | string | yes | One of: daily, weekly. |
| `handoffTime` | string | yes |  |
| `handoffWeekday` | integer | no |  |
| `startAt` | string (date-time) | yes |  |
| `userUids` | array of string (uuid) | no |  |

## Responses

### 201

On-call schedule created

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string (uuid) | yes |  |
| `name` | string | yes |  |
| `description` | string | no |  |
| `timezone` | string | yes |  |
| `rotationType` | string | yes | One of: daily, weekly. |
| `handoffTime` | string | yes | Handoff time of day in HH:MM (24h) |
| `handoffWeekday` | integer | no | 0 (Mon) .. 6 (Sun); only set for weekly rotation. |
| `startAt` | string (date-time) | yes |  |
| `icalEnabled` | boolean | yes |  |
| `userUids` | array of string (uuid) | no |  |
| `currentlyOnCall` | OncallUserRef | no |  |
| `currentlyOnCall.uid` | string (uuid) | yes |  |
| `currentlyOnCall.name` | string | yes |  |
| `currentlyOnCall.email` | string | yes |  |
| `createdAt` | string (date-time) | yes |  |
| `updatedAt` | string (date-time) | yes |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
