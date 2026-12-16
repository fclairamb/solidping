# Get a discovery scan with progress

`GET /api/v1/orgs/{org}/discovery/scans/{jobUid}`

Returns the scan job plus a uniform progress block for every scan type (chunked scans roll up their children; non-chunked scans report totalChunks=1).

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `jobUid` | path | string (uuid) | yes | Discovery scan job UID |

## Responses

### 200

Scan with progress

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | DiscoveryScan | no | A discovery scan job. Its UID is the scan UID. |
| `data.uid` | string | no |  |
| `data.type` | string | no | The underlying job type (e.g. network_discovery_plan, freebox_lan_discovery) |
| `data.status` | string | no |  |
| `data.config` | object | no |  |
| `data.scheduledAt` | string (date-time) | no |  |
| `data.createdAt` | string (date-time) | no |  |
| `data.updatedAt` | string (date-time) | no |  |
| `progress` | DiscoveryScanProgress | no | Uniform progress view for any scan. Non-chunked scans report totalChunks=1. |
| `progress.totalChunks` | integer | no |  |
| `progress.completedChunks` | integer | no |  |
| `progress.failedChunks` | integer | no |  |
| `progress.runningChunks` | integer | no |  |
| `progress.pendingChunks` | integer | no |  |
| `progress.derivedStatus` | string | no | One of: `pending`, `running`, `success`, `failed`. |
| `progress.groupCount` | integer | no | Distinct group_key count rolled up under the scan. |
| `progress.checkCount` | integer | no | Total suggested-check count rolled up under the scan. |
| `progress.region` | string | no | Private region an agent-run scan runs from. |
| `progress.lastErrorCode` | string | no | Error code of the agent-run scan's latest failed chunk. |

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
