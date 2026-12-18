# Resolve an AI agent (A2A) Agent Card

`POST /api/v1/orgs/{org}/integrations/a2a/resolve-card`

Fetches the Agent Card for the given AI agent (A2A) settings, which may not be saved yet, and describes the agent SolidPing would talk to: its name, skills and the protocol version of the JSONRPC interface it would use. Both the card URL and the interface URL the card advertises go through the egress policy. With `integrationUid`, stored secrets fill in the ones the request leaves empty. Always returns 200; inspect `success`.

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
| `settings` | object | no | `agent_card_url`, `auth` (none, bearer, api_key), `token`, `api_key_header`, `api_key_value`, `instructions`. |
| `integrationUid` | string | no |  |

## Responses

### 200

Resolution outcome

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `success` | boolean | yes |  |
| `error` | string | no |  |
| `agent` | object | no |  |
| `agent.name` | string | no |  |
| `agent.description` | string | no |  |
| `agent.protocolVersion` | string | no |  |
| `agent.interfaceUrl` | string | no |  |
| `agent.skills` | array of object | no |  |
| `agent.skills[].id` | string | no |  |
| `agent.skills[].name` | string | no |  |
| `agent.skills[].description` | string | no |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
