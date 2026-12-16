# List a check's versions

`GET /api/v1/orgs/{org}/checks/{checkUid}/versions`

The check's version history, newest first (spec 2026-10-03-06). A version is recorded on every change of the check definition (name, slug, description, type, public config, group, placement, quorum, enabled, period, labels), whoever made it. Secrets are never versioned. Proposed and rejected versions are listed too. The list items carry no snapshot. The last 100 applied versions are kept.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `checkUid` | path | string | yes | Check UID (UUID) or slug |
| `limit` | query | integer | no | Maximum number of versions to return (default and max 500). |

## Responses

### 200

Versions, newest first

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of CheckVersion | yes |  |
| `data[].version` | integer | yes | Per-check version number, starting at 1. |
| `data[].status` | string | yes | One of: `applied`, `proposed`, `rejected`. |
| `data[].origin` | string | yes | Where the change came from: user (dashboard session), api (API token), apply (config-as-code apply or import), mcp, system (no caller), ai_generate, ai_repair. One of: `user`, `api`, `apply`, `mcp`, `system`, `ai_generate`, `ai_repair`. |
| `data[].actorUserUid` | string | no | The user who made the change. Absent for system changes. |
| `data[].actorName` | string | no | The actor's name, or email when it has no name. |
| `data[].reason` | string | no | Optional one-line note, e.g. `restored v3`. |
| `data[].baseVersion` | integer | no | For a proposal, the applied version it was built on. |
| `data[].decidedByUserUid` | string | no | Who approved or rejected a proposal. |
| `data[].decidedAt` | string (date-time) | no |  |
| `data[].createdAt` | string (date-time) | yes |  |
| `data[].snapshot` | CheckVersionSnapshot | no | The versioned definition of a check. Only returned when reading a single version. Never contains secrets. |
| `data[].snapshot.name` | string | no |  |
| `data[].snapshot.slug` | string | no |  |
| `data[].snapshot.description` | string | no |  |
| `data[].snapshot.type` | string | no |  |
| `data[].snapshot.config` | object | no |  |
| `data[].snapshot.checkGroupUid` | string | no |  |
| `data[].snapshot.regions` | array of string | no | Pinned regions. Absent for an automatically placed check. |
| `data[].snapshot.placement` | string | no | One of: `pinned`, `auto`. |
| `data[].snapshot.regionCount` | integer | no |  |
| `data[].snapshot.regionPool` | array of string | no |  |
| `data[].snapshot.failQuorum` | string | no |  |
| `data[].snapshot.enabled` | boolean | no |  |
| `data[].snapshot.period` | string | no | Example: `"00:01:00"`. |
| `data[].snapshot.labels` | map of string | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
