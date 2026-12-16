# List the vendor status pages the vendor-status check offers

`GET /api/v1/check-types/vendor-status/catalog`

Public catalog of well-known Statuspage v2 providers (slug, name, url, category).

## Authentication

None, public endpoint.

## Responses

### 200

The catalog

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of object | yes |  |
| `data[].slug` | string | yes |  |
| `data[].name` | string | yes |  |
| `data[].url` | string | yes |  |
| `data[].category` | string | yes |  |
