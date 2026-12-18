# List regions available to an organization

`GET /api/v1/orgs/{org}/regions`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Responses

### 200

Available regions plus the org's default region set

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of Region | no |  |
| `data[].slug` | string | yes |  |
| `data[].emoji` | string | yes |  |
| `data[].name` | string | yes |  |
| `data[].private` | boolean | no | True for an org-private location served by deported agents. |
| `data[].capabilities` | RegionCapabilities | no | What a region's LIVE workers report they can do. Derived from worker heartbeats at read time, never configured. Additive: a client that ignores this object behaves exactly as before it existed. |
| `data[].capabilities.ipv4` | string | no | Whether checks pinned to `ipVersion: ipv4` can leave this region. Same three states and the same any-not-all rule as `ipv6` below; `unknown` is a real state and MUST NOT be rendered as `no`. One of: `yes`, `no`, `unknown`. |
| `data[].capabilities.ipv6` | string | no | Whether checks pinned to `ipVersion: ipv6` can leave this region. `yes` when at least one live worker there reports IPv6 egress (any-not-all: a job runs on one worker). `no` when live workers reported and none has it. `unknown` when nothing live has reported — no live worker, or only workers predating the capability report. `unknown` is a real state and MUST NOT be rendered as `no`. The value is a hint with a heartbeat of lag: it never gates execution, and the run-time egress pre-flight is the authority. One of: `yes`, `no`, `unknown`. |
| `data[].capabilities.browser` | string | no | Whether `browser` checks can actually run in this region, i.e. whether its live workers have a Chrome to drive — a reachable remote CDP endpoint, or a local Chrome/Chromium binary. Same three states and the same any-not-all rule as the families above; `unknown` (no live worker, or agents predating the probe) is a real state and MUST NOT be rendered as `no`. Advisory only: it drives a creation-time warning and never gates scheduling. One of: `yes`, `no`, `unknown`. |
| `data[].status` | string | no | Cloud regions on `GET /api/v1/orgs/{org}/regions` only. `offline` while the per-minute region sweep holds the region dark: checks are assigned to it and no worker is live, so a check pinned only there is not running. Absent on private regions (the org's own agent reports on those) and on the public `GET /api/v1/regions`. One of: `online`, `offline`. |
| `data[].offlineSince` | string (date-time) | no | Present when `status` is `offline`: the last time a worker of the region was seen, which is when it actually stopped. |
| `defaultRegions` | array of string | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
