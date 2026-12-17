# List what a browser-sealed secret for private regions must be sealed to

`GET /api/v1/orgs/{org}/sealing-recipients`

Returns the age recipients a browser must seal a check's secrets to for the listed private regions: the region key of a shared region, the active agents of a per-agent one. Any member of the org can call it. Without `region`, the list is empty and only the org's `browserSealingMode` is returned.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `region` | query | string | no | Comma-separated private regions of the org (`@dc1,@dc2`). At most 50 entries, counted before duplicates are removed; a longer list is refused with `400 VALIDATION_ERROR`. Duplicates are looked up once. A region that is not a private region of the org is refused with `400 VALIDATION_ERROR` too. |

## Responses

### 200

Recipients for the regions, plus the org's browser sealing mode

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of object | yes |  |
| `data[].kind` | string | yes | One of: `region`, `agent`. |
| `data[].region` | string | yes |  |
| `data[].agentUid` | string | no |  |
| `data[].agentName` | string | no |  |
| `data[].recipient` | string | yes | age X25519 recipient (`age1…`) |
| `data[].fingerprint` | string | yes |  |
| `browserSealingMode` | string | yes | One of: `optional`, `required`. |

### 400

Too many regions, or a region that is not a private region of the org

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
