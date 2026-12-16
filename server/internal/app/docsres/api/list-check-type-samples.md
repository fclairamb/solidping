# List sample configurations grouped by check type

`GET /api/v1/check-types/samples`

## Authentication

None, public endpoint.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `type` | query | string | no | Filter samples to a single check type |

## Responses

### 200

Sample configurations grouped by check type

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of CheckTypeSamples | no |  |
| `data[].checkType` | string | yes |  |
| `data[].samples` | array of CheckTypeSampleConfig | yes |  |
| `data[].samples[].name` | string | yes |  |
| `data[].samples[].slug` | string | yes |  |
| `data[].samples[].periodSeconds` | integer | yes |  |
| `data[].samples[].config` | object | yes |  |
