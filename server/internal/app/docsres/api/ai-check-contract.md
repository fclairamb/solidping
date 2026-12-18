# Turn a prompt into a contract for an AI-authored js check

`POST /api/v1/orgs/{org}/checks/ai/contract`

First step of the "Describe it" flow (spec 2026-10-03-07): the LLM turns the user's description into an ordered list of human-readable assertions, returned for the user to confirm. Nothing is saved. 404 when no AI provider is configured (SP_AI_PROVIDER empty). 429 when the organization spent its daily AI token budget (maxAiTokensPerDay).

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
| `prompt` | string | yes | What to watch, in plain words. |

## Responses

### 200

The proposed contract

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `contract` | array of string | yes |  |
| `model` | string | yes |  |
| `usage` | AIUsage | no |  |
| `usage.inputTokens` | integer | no |  |
| `usage.outputTokens` | integer | no |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 429

Too many requests

Body: an `Error` object (`title`, `code`, `detail`).
