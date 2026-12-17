# Disable the iCal feed for an on-call schedule

`POST /api/v1/orgs/{org}/on-call-schedules/{uid}/ical-feed/disable`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | On-call schedule UID |

## Responses

### 204

Feed disabled

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
