# Switch pinned checks to automatic placement

`POST /api/v1/orgs/{org}/checks/auto-placement`

**Deprecated.**

**Deprecated, removed after 2026-12-15**: use `PATCH /api/v1/orgs/{org}/checks` with `{"placement": "auto"}`. Responses carry `Deprecation` and `Sunset` headers. The checks list's bulk action (spec 2026-09-25-06). Each eligible check becomes `placement: auto` with `regionCount` = its current region count and an empty pool; its regions and jobs are untouched, so neither its cost nor where it runs today changes — it only gains failover when one of its regions goes dark. Passive checks and checks naming a private (`@`) region are skipped. With no `checkUids`, every eligible pinned, non-internal check of the organization is switched.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Request body

Optional.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `checkUids` | array of string | no | Limit the switch to these checks, at most 1000 (more is a 400). Omit for every eligible check. |
| `dryRun` | boolean | no | Report what would be switched without writing anything. |

## Responses

### 200

The checks switched (or that would be, with dryRun)

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `dryRun` | boolean | no |  |
| `data` | array of object | no |  |
| `data[].uid` | string | no |  |
| `data[].slug` | string | no |  |
| `data[].name` | string | no |  |
| `data[].regions` | array of string | no |  |
| `data[].regionCount` | integer | no |  |
| `skipped` | array of object | no | Named checks left pinned, with the reason. |
| `skipped[].uid` | string | no |  |
| `skipped[].slug` | string | no |  |
| `skipped[].reason` | string | no | One of: `not_found`, `already_auto`, `passive`, `no_region`, `private_region`, `read_only`. |

### 400

More than 1000 entries in `checkUids`

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
