# Download a release asset for the agent self-update

`GET /api/v1/agent/releases/{version}/{asset}`

A self-updating agent (SP_AGENT_SELF_UPDATE) downloads the release binary of the server's version through this route, then verifies it against the checksums file. Authenticated with the agent's Ed25519 signed headers (X-Sp-Agent-Uid, X-Sp-Timestamp, X-Sp-Nonce, X-Sp-Signature, signature version 2), never a bearer token. Answers a 307 to the GitHub release asset.

## Authentication

None, public endpoint.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `version` | path | string | yes | Release version, strict x.y.z |
| `asset` | path | string | yes | Release asset One of: `solidping-linux-amd64.gz`, `solidping-linux-arm64.gz`, `solidping-linux-riscv64.gz`, `solidping-checksums.txt`. |

## Responses

### 307

Redirect to the GitHub release asset

### 400

Not a release version, or an asset that is not forwarded

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Missing or invalid agent signature, or a revoked agent

Body: an `Error` object (`title`, `code`, `detail`).
