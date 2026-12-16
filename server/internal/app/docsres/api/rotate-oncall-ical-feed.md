# Rotate the iCal feed secret for an on-call schedule

`POST /api/v1/orgs/{org}/on-call-schedules/{uid}/ical-feed/rotate`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | On-call schedule UID |

## Responses

### 200

Feed secret rotated; new secret and URL returned

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `secret` | string | yes |  |
| `url` | string | yes |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
