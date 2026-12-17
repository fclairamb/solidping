# Write and test a js check script from a confirmed contract

`POST /api/v1/orgs/{org}/checks/ai/generate`

Runs SolidPing's agent loop: the LLM explores the target (fetch_page, browser_snapshot) and tests its script (run_script) until a run returns up or the turn cap (SP_AI_MAX_TURNS) is hit. Returns the script, its last run and the js config to save through POST /checks (without the secrets, which only the caller holds). The LLM only ever sees secret names. Nothing is saved. 422 with the last attempt when no script passed. 404 when no AI provider is configured, or when checkUid names no js check of the org. Send `Accept: application/x-ndjson` to get the progress streamed: a 200 whose body is one JSON object per line, `turn`, `message`, `tool`, `toolResult` and `ping` lines while it runs, then a last `result` line (`result` holds the 200 body) or `error` line (`httpStatus` and `response` hold what the plain call would have answered).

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
| `prompt` | string | yes |  |
| `contract` | array of string | yes |  |
| `env` | map of string | no |  |
| `secrets` | map of string | no | Secret values used to run the script, never sent to the LLM. |
| `repair` | string | no | One of: `off`, `propose`, `auto`. |
| `checkUid` | string | no | Regenerate this existing js check. Its stored secrets fill every name `secrets` does not carry (a typed value wins). Nothing is saved: send the returned config through PATCH /checks/{checkUid}. |

## Responses

### 200

A script that passed its test run

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `script` | string | yes |  |
| `config` | object | yes | The js check config to save (script, env, ai), without secrets. |
| `secretNames` | array of string | no |  |
| `lastRun` | AIScriptRun | yes |  |
| `lastRun.status` | string | yes | up, down, timeout or error. |
| `lastRun.durationMs` | integer | no |  |
| `lastRun.output` | object | no |  |
| `lastRun.metrics` | object | no |  |
| `model` | string | yes |  |
| `turns` | integer | no |  |
| `usage` | AIUsage | no |  |
| `usage.inputTokens` | integer | no |  |
| `usage.outputTokens` | integer | no |  |

Content type: `application/x-ndjson`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `type` | string | yes | One of: `turn`, `message`, `tool`, `toolResult`, `ping`, `result`, `error`. |
| `turn` | integer | no |  |
| `maxTurns` | integer | no |  |
| `text` | string | no | `message`: what the model wrote, without code blocks. |
| `tool` | string | no | One of: `run_script`, `fetch_page`, `browser_snapshot`. |
| `url` | string | no |  |
| `final` | boolean | no | `run_script`: the finished script rather than a probe. |
| `status` | string | no | `toolResult`: the run status (up, down, error). |
| `detail` | string | no |  |
| `error` | string | no | `toolResult`: why the tool call failed. |
| `durationMs` | integer (int64) | no |  |
| `result` | AICheckGenerated | no |  |
| `result.script` | string | yes |  |
| `result.config` | object | yes | The js check config to save (script, env, ai), without secrets. |
| `result.secretNames` | array of string | no |  |
| `result.lastRun` | AIScriptRun | yes |  |
| `result.lastRun.status` | string | yes | up, down, timeout or error. |
| `result.lastRun.durationMs` | integer | no |  |
| `result.lastRun.output` | object | no |  |
| `result.lastRun.metrics` | object | no |  |
| `result.model` | string | yes |  |
| `result.turns` | integer | no |  |
| `result.usage` | AIUsage | no |  |
| `result.usage.inputTokens` | integer | no |  |
| `result.usage.outputTokens` | integer | no |  |
| `httpStatus` | integer | no | `error` line: the HTTP status the plain call would have answered. |
| `response` | object | no | `error` line: the body the plain call would have answered. |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 422

No script passed its test run

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `title` | string | yes |  |
| `code` | string | yes | One of: `AI_GENERATION_FAILED`. |
| `detail` | string | no |  |
| `lastScript` | string | no |  |
| `lastRun` | AIScriptRun | no |  |
| `lastRun.status` | string | yes | up, down, timeout or error. |
| `lastRun.durationMs` | integer | no |  |
| `lastRun.output` | object | no |  |
| `lastRun.metrics` | object | no |  |
| `turns` | integer | no |  |
| `explanation` | string | no | The model's last message, often why it gave up. |

### 429

Too many requests

Body: an `Error` object (`title`, `code`, `detail`).
