# Get the run in progress of a multi-step check

`GET /api/v1/orgs/{org}/checks/{checkUid}/run`

A multi-step check (the website crawl) runs as a series of short slices, each saving its progress. This returns the run in progress: its uid, start, completed slices and the progress of its last slice (for a crawl `pagesDone`, `maxPages`, `queued`, `findings`, `phase`). `{"running": false}` when no run is in progress, and for every check type that does not run in steps.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `checkUid` | path | string | yes | Check UID (UUID) or slug |

## Responses

### 200

The run in progress, or running false

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `running` | boolean | yes |  |
| `runUid` | string (uuid) | no |  |
| `startedAt` | string (date-time) | no |  |
| `steps` | integer | no | Slices completed so far. |
| `progress` | object | no | Progress reported by the last slice. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
