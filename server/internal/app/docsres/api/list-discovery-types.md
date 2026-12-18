# List registered discovery types

`GET /api/v1/orgs/{org}/discovery/types`

Returns the discovery types (lan, freebox, …) available to drive a scan, so a client can build its type picker without hard-coding the set.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Responses

### 200

Registered discovery types

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of DiscoveryType | no |  |
| `data[].type` | string | no | User-facing discovery type id. Example: `"lan"`. |
| `data[].source` | string | no | The discovery source rows from this type carry. Example: `"lan"`. |
| `data[].serverAvailable` | boolean | no | False when the server itself may not run this type (lan under an enforcing egress policy): a scan then needs a private region. |
