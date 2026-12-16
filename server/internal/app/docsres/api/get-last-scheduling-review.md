# Last daily scheduling review

`GET /api/mgmt/scheduling/review/last`

The region sizing verdicts of the last daily scheduling review, as the job stored them. Runs nothing, so it is cheap to poll. `data` is null until a daily review has run. Super-admin guarded.

## Authentication

`Authorization: Bearer <token>`.

## Responses

### 200

Last scheduling review

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | object, nullable | no | The region verdicts of the last daily scheduling review. |
| `data.at` | string (date-time) | no |  |
| `data.regions` | array of object | no |  |
| `data.regions[].region` | string | no | Job region; empty for region-less jobs. |
| `data.regions[].verdict` | string | no | One of: `add`, `remove`, `ok`, `unknown`. |
| `data.regions[].adviceCode` | string | no | The advice of a region as a code, for a client to word it. One of: `no_worker`, `pool_unreported`, `raise_pool`, `add_worker`, `remove_worker`, `lower_pool`, `ok`. |
| `data.regions[].advice` | string | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).
