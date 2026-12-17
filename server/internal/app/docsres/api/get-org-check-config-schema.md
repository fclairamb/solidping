# Get a check type's config JSON Schema, org plugin types included

`GET /api/v1/orgs/{org}/check-types/{type}/schema`

Same document as `GET /api/v1/checks/schema/{type}`, plus the plugin
check types (`x-` prefix) this organization's private-location agents
reported. Those are stored per organization, so their schema is served
while the agent is offline, and never to another organization. A plugin
schema is the validator of its type.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `type` | path | string | yes | Check type, built-in or `x-` plugin type |

## Responses

### 200

The check type's config schema

Content type: `application/schema+json`

Type: `object`. A JSON Schema document (draft 2020-12)

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
