# List discovered (suggested) checks

`GET /api/v1/orgs/{org}/discovery/checks`

Returns suggested checks for the org, ordered by group then slug so clients can render them grouped by groupKey.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `jobUid` | query | string | no | Filter to one scan's checks |
| `group` | query | string | no | Narrow to one group (groupKey) |
| `source` | query | string | no | Comma-separated discovery sources (e.g. "lan,freebox") |
| `promoted` | query | boolean | no | Filter by promotion state |

## Responses

### 200

Discovered checks

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of DiscoveredCheck | no |  |
| `data[].uid` | string | no |  |
| `data[].organizationUid` | string | no |  |
| `data[].jobUid` | string | no | The scan UID (plan UID for chunked scans) |
| `data[].source` | string | no | Example: `"lan"`. |
| `data[].region` | string | no | Private region (@slug) of the scan that found the row; omitted when the server found it. Promotion pins the created check to it. |
| `data[].groupKey` | string | no | Stable grouping identity (IP, container ID, workload uid) |
| `data[].groupLabel` | string | no | Display label (hostname-or-IP, container name, "ns/name") |
| `data[].name` | string | no |  |
| `data[].slug` | string | no |  |
| `data[].type` | string | no | Check type (http\|tcp\|icmp\|docker\|kubernetes…) |
| `data[].config` | object | no |  |
| `data[].metadata` | object | no | Denormalized group-display hints (identical across a group's rows) |
| `data[].promotedToCheckUid` | string, nullable | no |  |
| `data[].discoveredAt` | string (date-time) | no |  |
