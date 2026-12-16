# Delete several checks at once

`DELETE /api/v1/orgs/{org}/checks`

Deletes the checks of `checkUids` with the rules of a single check delete (spec 2026-11-21-03). Per-check: a check that cannot be deleted is reported in `skipped` with a code and the others are still deleted. Codes: `not_found` (also a check of another organization), `read_only` (demo), `internal`, `managed` (carries the `solidping-managed` label, the next apply would recreate it), `tunnel_in_use`, `broker_in_use` (an `mqtt` check that `mqtt-listen` checks listen through), `error`. `dryRun` evaluates every check and deletes nothing. Same permission as a single delete.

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
| `checkUids` | array of string | yes |  |
| `dryRun` | boolean | no |  |

## Responses

### 200

Per-check results

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `dryRun` | boolean | yes |  |
| `deleted` | array of string | yes | The checks deleted (or, on a dry run, that would be). |
| `skipped` | array of object | yes |  |
| `skipped[].checkUid` | string | yes |  |
| `skipped[].code` | string | yes | One of: `not_found`, `read_only`, `internal`, `managed`, `tunnel_in_use`, `broker_in_use`, `error`. |
| `skipped[].detail` | string | no |  |

### 400

No check, or more than 1000 entries in `checkUids`

Body: an `Error` object (`title`, `code`, `detail`).
