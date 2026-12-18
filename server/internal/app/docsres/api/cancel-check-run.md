# Cancel the run in progress of a multi-step check

`DELETE /api/v1/orgs/{org}/checks/{checkUid}/run`

Drops the run in progress: its saved progress is deleted and the check is scheduled for its next regular run. No result is written for the canceled run. A no-op when no run is in progress. Requires write access (viewers get 403).

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `checkUid` | path | string | yes | Check UID (UUID) or slug |

## Responses

### 204

The run is canceled (or there was none)

### 400

The check type does not run in steps

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
