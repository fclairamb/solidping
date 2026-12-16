# Run a check once, now

`POST /api/v1/orgs/{org}/checks/{checkUid}/run-now`

"Run now": runs any check once, on demand, in every region, instead of waiting for its next period. Each region's job is made due at once and the workers are told; a region whose job is mid-run keeps the request and runs again as soon as that run ends (its current run started before the request, so it is not the answer). Every region is reported `queued`. The results go through the normal path, so they can open or resolve an incident like any scheduled result. A result with `periodStart >= requestedAt` is this request's answer. This is an action path: it does not create the multi-step run resource at `…/run`. Rate limited per check and per organization (3 per minute and 60 per hour; browser, js, rdp and vnc checks 1 per minute and 20 per hour); a refusal carries `Retry-After`. Requires write access (viewers get 403).

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `checkUid` | path | string | yes | Check UID (UUID) or slug |

## Responses

### 200

The run is requested

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `requestedAt` | string (date-time) | yes | When the request was recorded (microsecond precision). A result with a later or equal `periodStart` answers it. |
| `regions` | array of object | yes |  |
| `regions[].region` | string | yes |  |
| `regions[].status` | string | yes | `queued`: the region runs now, or right after the run it is in the middle of. (`running` is no longer returned.) One of: `queued`. |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 409

The check has no scheduled run (it is disabled)

Body: an `Error` object (`title`, `code`, `detail`).

### 429

Rate limited (code `RATE_LIMITED`). `Retry-After` gives the seconds until the refusing window reopens.

Body: an `Error` object (`title`, `code`, `detail`).
