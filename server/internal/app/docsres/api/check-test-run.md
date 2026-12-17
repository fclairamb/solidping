# Run an unsaved js check once

`POST /api/v1/orgs/{org}/checks/test-run`

Runs a js check definition that is not saved yet, once, on the API node, and returns its status, output and named steps. Nothing is stored or notified. Needs the `user` role (a viewer gets 403). Limits, all fixed: 1 test run in flight per organization and 4 per API node (a 429 with `Retry-After: 5` when either is reached), 20 test runs per minute per organization (a 429 with `Retry-After: 60` past it), 30s per run, and test runs hold at most 2 of the node's 4 browser slots, the other 2 staying for the scheduled browser checks.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `type` | string | yes | One of: `js`. |
| `config` | object | yes |  |
| `config.script` | string | yes |  |
| `config.env` | map of string | no |  |
| `config.secrets` | map of string | no |  |
| `config.timeout` | string | no | A Go duration, at most 30s (the default). |

## Responses

### 200

The run's outcome

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `status` | string | yes |  |
| `durationMs` | integer (int64) | yes |  |
| `message` | string | no |  |
| `output` | object | no |  |
| `metrics` | object | no |  |
| `steps` | array of object | yes |  |
| `screenshot` | object | no |  |
| `screenshot.format` | string | no |  |
| `screenshot.data` | string | no | Base64 image. |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 429

Too many requests

Body: an `Error` object (`title`, `code`, `detail`).
