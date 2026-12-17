# Update several checks at once

`PATCH /api/v1/orgs/{org}/checks`

Applies one set of `changes`, shaped like a single-check PATCH body, to every check of `checkUids`, with exactly the semantics of that PATCH (spec 2026-11-05-01). Only the fields of `BulkCheckChanges` are accepted; any other field is a `VALIDATION_ERROR`, never silently ignored. Per-check: a check the changes cannot apply to (a placement change on a passive check, a value its PATCH would reject, a read-only demo check, a check not in this organization) is reported in `skipped` and the others are still updated. `dryRun` runs every validation and writes nothing; it checks each check against the current state, so it cannot see a plan limit only the earlier checks of the same batch would exhaust.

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
| `changes` | BulkCheckChanges | yes | The fields of a single-check PATCH that a bulk update accepts, with the same meaning (see `UpdateCheckRequest`). |
| `changes.enabled` | boolean | no |  |
| `changes.resolveOpenIncidents` | boolean | no |  |
| `changes.period` | string | no |  |
| `changes.checkGroupUid` | string | no | UID of a check group of the org; an empty string takes the checks out of their group. |
| `changes.placement` | string | no | One of: `pinned`, `auto`. |
| `changes.regions` | array of string | no |  |
| `changes.regionCount` | integer | no |  |
| `changes.regionPool` | array of string | no |  |
| `changes.confirmationPeriodSeconds` | integer | no |  |
| `changes.recoveryPeriodSeconds` | integer | no |  |
| `dryRun` | boolean | no |  |

## Responses

### 200

Per-check results

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `dryRun` | boolean | yes |  |
| `data` | array of object | yes | The checks updated (or, on a dry run, that would be). |
| `data[].uid` | string | yes |  |
| `data[].slug` | string | no |  |
| `data[].name` | string | no |  |
| `skipped` | array of object | yes |  |
| `skipped[].uid` | string | yes |  |
| `skipped[].slug` | string | no |  |
| `skipped[].reason` | string | yes | One of: `not_found`, `read_only`, `rejected`, `error`. |
| `skipped[].message` | string | no |  |
| `warnings` | array of object | no |  |
| `warnings[].name` | string | no |  |
| `warnings[].message` | string | no |  |
| `warnings[].code` | string | no |  |

### 400

No check, more than 1000 entries in `checkUids` (counted as sent, duplicates included), no change, a field a bulk update does not support, or an unknown region

Body: an `Error` object (`title`, `code`, `detail`).
