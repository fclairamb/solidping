# Reconcile a config-as-code manifest (checks, channels, maintenance windows, status pages)

`POST /api/v1/orgs/{org}/apply`

Kind-neutral alias of `POST /checks/apply`, which keeps working. The body is a JSON or YAML manifest (the export document) that may carry `checks`, `channels`, `maintenanceWindows` and `statusPages`; at least one must be non-empty. A kind whose array is absent or empty is not reconciled, so it is never pruned. Kinds are applied in dependency order (checks, channels, maintenance windows, status pages); cross-references are by check slug. Ownership of non-check rows is the `managedBy` column (the manifest name); `prune=true` deletes only rows owned by the manifest, under one deletion cap across all kinds. Admin only.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `dryRun` | query | boolean | no | Compute the plan and write nothing |
| `prune` | query | boolean | no | Delete managed rows absent from the manifest |
| `force` | query | boolean | no | Lift the deletion cap |
| `deletionCap` | query | integer | no | Deletion cap (default 10) |

## Request body

Required.

Content type: `application/json`

Type: `object`

Content type: `application/yaml`

Type: `object`

## Responses

### 200

The plan and the counts

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `manifest` | string | yes |  |
| `dryRun` | boolean | yes |  |
| `pruned` | boolean | yes |  |
| `created` | integer | yes |  |
| `updated` | integer | yes |  |
| `unchanged` | integer | yes |  |
| `deleted` | integer | yes |  |
| `unmanaged` | integer | yes |  |
| `plan` | array of ApplyPlanEntry | yes |  |
| `plan[].kind` | string | yes | One of: `check`, `channel`, `maintenanceWindow`, `statusPage`. |
| `plan[].slug` | string | yes |  |
| `plan[].previousSlug` | string | no |  |
| `plan[].action` | string | yes | One of: `create`, `update`, `unchanged`, `rename`, `delete`, `unmanaged`. |
| `plan[].reason` | string | no |  |
| `plan[].changes` | array of object | no | Field-level diff behind an update; secret values are masked. |
| `plan[].changes[].field` | string | no |  |
| `plan[].changes[].from` | string | no |  |
| `plan[].changes[].to` | string | no |  |
| `warnings` | array of string | no |  |
| `errors` | array of object | no |  |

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
