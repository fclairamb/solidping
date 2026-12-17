# Reject a proposed version

`POST /api/v1/orgs/{org}/checks/{checkUid}/versions/{version}/reject`

Marks a proposed version rejected. The check is not changed. 409 when the version is not a pending proposal.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `checkUid` | path | string | yes | Check UID (UUID) or slug |
| `version` | path | integer | yes | The version number (starts at 1). |

## Responses

### 200

OK

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `version` | integer | yes | Per-check version number, starting at 1. |
| `status` | string | yes | One of: `applied`, `proposed`, `rejected`. |
| `origin` | string | yes | Where the change came from: user (dashboard session), api (API token), apply (config-as-code apply or import), mcp, system (no caller), ai_generate, ai_repair. One of: `user`, `api`, `apply`, `mcp`, `system`, `ai_generate`, `ai_repair`. |
| `actorUserUid` | string | no | The user who made the change. Absent for system changes. |
| `actorName` | string | no | The actor's name, or email when it has no name. |
| `reason` | string | no | Optional one-line note, e.g. `restored v3`. |
| `baseVersion` | integer | no | For a proposal, the applied version it was built on. |
| `decidedByUserUid` | string | no | Who approved or rejected a proposal. |
| `decidedAt` | string (date-time) | no |  |
| `createdAt` | string (date-time) | yes |  |
| `snapshot` | CheckVersionSnapshot | no | The versioned definition of a check. Only returned when reading a single version. Never contains secrets. |
| `snapshot.name` | string | no |  |
| `snapshot.slug` | string | no |  |
| `snapshot.description` | string | no |  |
| `snapshot.type` | string | no |  |
| `snapshot.config` | object | no |  |
| `snapshot.checkGroupUid` | string | no |  |
| `snapshot.regions` | array of string | no | Pinned regions. Absent for an automatically placed check. |
| `snapshot.placement` | string | no | One of: `pinned`, `auto`. |
| `snapshot.regionCount` | integer | no |  |
| `snapshot.regionPool` | array of string | no |  |
| `snapshot.failQuorum` | string | no |  |
| `snapshot.enabled` | boolean | no |  |
| `snapshot.period` | string | no | Example: `"00:01:00"`. |
| `snapshot.labels` | map of string | no |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 409

Resource conflict

Body: an `Error` object (`title`, `code`, `detail`).
