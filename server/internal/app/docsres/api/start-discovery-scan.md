# Start a discovery scan

`POST /api/v1/orgs/{org}/discovery/scans`

Admin only. The generic body is `{type, parameters}`; the discovery-type
registry validates the parameters and resolves the job to enqueue. For LAN,
parameters are `{cidrs, ports?, concurrency?, timeout?}`; for Freebox,
`{channelUid}`; for Container, `{hosts, timeout?}` where each host is a
Docker-compatible endpoint (`unix://` or `tcp://`); for Kubernetes,
`{clusterUid, namespaces?, timeout?}` where `clusterUid` references a
stored Kubernetes cluster connection (empty `namespaces` scans every
visible namespace).

A `lan` scan may carry a top-level `region` (one of the organization's
private regions, `@slug`): the region's agents run it, never the
server. It needs an admin membership of the organization (no super
admin bypass, refused under impersonation), a live agent of that
region whose operator enabled discovery, at most 32 ports, and room in
the organization's daily agent address quota.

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
| `type` | string | yes | A registered discovery type (see /discovery/types) Example: `"lan"`. |
| `region` | string | no | lan only. A private region of the organization (@slug) whose agents run the scan instead of the server. Example: `"@dc1"`. |
| `parameters` | object | no | Type-specific parameters. LAN -> {cidrs, ports?, concurrency?, timeout?}; Freebox -> {channelUid}; Container -> {hosts, timeout?}; Kubernetes -> {clusterUid, namespaces?, timeout?}. Example: `{"cidrs":["192.168.1.0/24"]}`. |

## Responses

### 201

Scan started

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

### 400

Unknown discovery type (DISCOVERY_UNKNOWN_TYPE)

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

The referenced Kubernetes cluster connection was not found (KUBERNETES_CLUSTER_NOT_FOUND)

Body: an `Error` object (`title`, `code`, `detail`).

### 409

A scan of this type is already running (DISCOVERY_ALREADY_RUNNING), or a Freebox channel is not paired (FREEBOX_NOT_GRANTED)

Body: an `Error` object (`title`, `code`, `detail`).

### 422

Invalid parameters (DISCOVERY_INVALID_PARAMETERS), range too large (DISCOVERY_RANGE_TOO_LARGE), a region on a non-lan type (VALIDATION_ERROR), no live agent of the region runs discovery (DISCOVERY_REGION_UNAVAILABLE), or the daily agent address quota is spent (DISCOVERY_QUOTA_EXCEEDED)

Body: an `Error` object (`title`, `code`, `detail`).
