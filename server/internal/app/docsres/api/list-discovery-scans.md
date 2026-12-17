# List discovery scans

`GET /api/v1/orgs/{org}/discovery/scans`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Responses

### 200

List of scans (one entry per user-initiated scan; fan-out child chunks are omitted)

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of DiscoveryScan | no |  |
| `data[].uid` | string | no |  |
| `data[].type` | string | no | The underlying job type (e.g. network_discovery_plan, freebox_lan_discovery) |
| `data[].status` | string | no |  |
| `data[].config` | object | no |  |
| `data[].scheduledAt` | string (date-time) | no |  |
| `data[].createdAt` | string (date-time) | no |  |
| `data[].updatedAt` | string (date-time) | no |  |
