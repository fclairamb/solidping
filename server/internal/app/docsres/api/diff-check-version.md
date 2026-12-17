# Diff a version against another one

`GET /api/v1/orgs/{org}/checks/{checkUid}/versions/{version}/diff`

The fields that differ between this version and `against` (default: the applied version before it). Config and labels diff per key (`config.url`, `labels.env`). `against` is null for the first version, which is diffed against nothing.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `checkUid` | path | string | yes | Check UID (UUID) or slug |
| `version` | path | integer | yes | The version number (starts at 1). |
| `against` | query | integer | no | The version to compare with. Defaults to the previous applied version. |

## Responses

### 200

The field diff

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `version` | integer | yes |  |
| `against` | integer, nullable | yes | The version compared with; null for the first version. |
| `changes` | array of CheckFieldChange | yes |  |
| `changes[].field` | string | yes |  |
| `changes[].from` | string | yes |  |
| `changes[].to` | string | yes |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
