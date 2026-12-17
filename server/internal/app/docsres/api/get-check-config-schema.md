# Get a check type's config JSON Schema

`GET /api/v1/checks/schema/{type}`

The generated JSON Schema (draft 2020-12) of one check type's `config`
object, served as `application/schema+json`.

**Descriptive only** — see the catalog endpoint above. Each document
repeats it in its own `description` and `x-solidping-validation`, and
lists what it knowingly does not encode in `x-solidping-notes`. Secret
keys carry `"format": "solidping-secret-ref"`.

## Authentication

None, public endpoint.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `type` | path | string | yes | Check type, as returned by `GET /api/v1/check-types` |

## Responses

### 200

The check type's config schema

Content type: `application/schema+json`

Type: `object`. A JSON Schema document (draft 2020-12)

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
