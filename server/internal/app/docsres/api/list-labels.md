# List label key/value suggestions

`GET /api/v1/orgs/{org}/labels`

Returns distinct label keys, or distinct values for a given key when the "key" query parameter is set, with usage counts for popularity sort.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `key` | query | string | no | When set, list distinct values for this key instead of keys |
| `q` | query | string | no | Prefix filter on the returned keys/values |
| `limit` | query | integer | no | Maximum results (1-200) |
| `labels` | query | string | no | Scope the counts to checks carrying these labels (`k1:v1,k2:v2`). When listing the values of a key, the filter on that key is ignored. At most 20 pairs; more answers 400 VALIDATION_ERROR. |
| `status` | query | string | no | Scope the counts to checks in these statuses (comma-separated, as on the checks list) |
| `type` | query | string | no | Scope the counts to these check types (comma-separated). At most 50 values; more answers 400 VALIDATION_ERROR. |
| `checkGroupUid` | query | string | no | Scope the counts to a check group UID, or `none` for ungrouped checks |
| `internal` | query | string | no | Scope the counts to internal checks (`true`, `false` or `all`) |
| `checkQuery` | query | string | no | Free-text search of the checks list (name/slug), scoping the counts |

## Responses

### 200

List of label suggestions

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of LabelSuggestion | no |  |
| `data[].value` | string | yes |  |
| `data[].count` | integer | yes |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
