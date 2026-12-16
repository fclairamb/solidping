# Validate a check configuration, or a whole config-as-code document

`POST /api/v1/orgs/{org}/checks/validate`

Runs the same validation the create/update paths run, but never writes.

CONTENT-NEGOTIATED: a body carrying a top-level `checks` list (JSON or YAML) is a whole export/manifest document and answers with ValidateDocumentResponse — every issue, each with a stable machine `code`. Anything else is a single check definition and answers with ValidateCheckResponse, unchanged.

Authorization differs per body, deliberately. A document needs only organization MEMBERSHIP: validating writes nothing, and a CI job asking "is this file valid?" must not need a token that can delete checks. A single check keeps the write floor (role `user` or above). /import and /apply remain admin-only.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `plan` | query | boolean | no | Document bodies only, and org admin only: also return the reconcile plan — what applying this document would create, update, leave unchanged, delete or refuse to adopt. Ignored for a single check. |

## Request body

Required. A single check definition, or a whole export/manifest document (`{version, organization, secrets, defaults, checks[]}`) as JSON or YAML. The document form is detected from a top-level `checks` list.

Content type: `application/json`

Variant `ValidateCheckRequest`:

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `type` | string | yes | Check type (http, tcp, ping, dns, ssl, ...) |
| `slug` | string | no | Proposed slug. Validated for format and, within the organization, for uniqueness against live checks. |
| `config` | object | yes |  |
| `regions` | array of string | no | Proposed region set. Needed by the tunnel region rules, the region-capability hints and the checks-per-minute projection — a check executes once per region per period. |
| `placement` | string | no | Proposed placement intent, validated by the same rules as create. The response's warnings carry `PLACEMENT_REGION_COUNT_REDUCED` when the automatic placement would run from fewer regions than asked. One of: `pinned`, `auto`. |
| `regionCount` | integer | no |  |
| `regionPool` | array of string | no |  |
| `failQuorum` | one of string, integer | no | Multi-region quorum: how many of the check's regions must be failing, for the confirmation period, before the check is down and an incident opens. `default` is all regions for one or two regions and a majority for three or more; `all` keeps the per-result rule (any passing region resets the confirmation); `majority` is floor(N/2)+1; a whole number (1-100, clamped to the region count) is that many regions. Fewer failing regions than the quorum is a regional issue: the check reads `warning` and no incident opens. Accepted as a JSON string or number; a count is returned as a number. Ignored for passive checks, which have no regions. Example: `"majority"`. |
| `period` | string | no | Proposed execution interval (`HH:MM:SS` or a Go duration). Optional; when absent, neither the per-type period bounds nor the checks-per-minute projection are evaluated. |
| `enabled` | boolean | no | Proposed enabled state; absent means enabled. A disabled check is scheduled nowhere and can never push the organization over its checks-per-minute cap. |
| `excludeCheckUid` | string | no | UID of the check being edited. Its slug is then not reported as a collision with itself, and the checks-per-minute projection replaces its stored row instead of adding a second one. Omit when creating. |
| `dependsOn` | array of ExportedDependency | no |  |
| `dependsOn[].parentSlug` | string | yes | Slug of the parent check this check depends on. |
| `dependsOn[].kind` | string | no | One of: `hard`, `soft`. Default: `"hard"`. |
| `dependsOn[].description` | string | no |  |

Variant `ValidateDocumentRequest`:

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `version` | integer | no | 1 or 2. |
| `organization` | string | no |  |
| `secrets` | string | no | "stripped" on every export. It tells the validator that the document deliberately omits declared secrets, so a checker complaining that one is missing is suppressed — but only for a check that already exists, where the import merge really does restore it. |
| `defaults` | object | no | Document-wide defaults each check may override (v2). |
| `checks` | array of object | yes |  |

Content type: `application/yaml`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `version` | integer | no | 1 or 2. |
| `organization` | string | no |  |
| `secrets` | string | no | "stripped" on every export. It tells the validator that the document deliberately omits declared secrets, so a checker complaining that one is missing is suppressed — but only for a check that already exists, where the import merge really does restore it. |
| `defaults` | object | no | Document-wide defaults each check may override (v2). |
| `checks` | array of object | yes |  |

## Responses

### 200

Validation result. ValidateCheckResponse for a single check; ValidateDocumentResponse (`{valid, issues[], plan?}`) when the body was a whole document.

Content type: `application/json`

Variant `ValidateCheckResponse`:

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `valid` | boolean | yes | False exactly when `fields` is non-empty. Warnings never make a configuration invalid. |
| `fields` | array of ValidationErrorField | no | Every blocking finding, not just the first. Codes in use: `UNSUPPORTED_TYPE`, `INVALID_CONFIG`, `INVALID_PERIOD`, `INVALID_SLUG`, `SLUG_TAKEN`, `INVALID_DEPENDS_ON`. `SLUG_TAKEN` is advisory by nature — the value can be claimed between this answer and the save, so creation still answers 409. |
| `fields[].name` | string | yes | Field name the finding is about. |
| `fields[].message` | string | yes | Human-readable message for this field. |
| `fields[].severity` | string | no | How the finding should be treated. ABSENT MEANS `error`: the field was added after this shape shipped, and a producer that omits it is always reporting a blocking error. Only `error` findings make a validation response invalid; `warning` and `info` never block. One of: `error`, `warning`, `info`. |
| `fields[].code` | string | no | Stable machine identifier for the rule that produced this finding (e.g. `SLUG_TAKEN`, `ORG_RATE_OVER_LIMIT`). Absent when the producer has no code to offer, in which case clients fall back to `name` + `message`. |
| `fields[].rule` | string | no | The specific check-config rule behind an `INVALID_CONFIG` finding, for clients that translate the message (`required`: the field must be set). Absent when the rule has no identifier yet; fall back to `message`. One of: `required`. |
| `warnings` | array of ValidationErrorField | no | Advisory, per-field notes that do NOT make the configuration invalid — `valid` stays true and the write path accepts it. `REGION_NO_IPV6` / `REGION_NO_BROWSER` report a region whose live workers advertise no IPv6 egress or no headless Chrome; those are deliberately warnings and never rejections, because the advertised capability lags reality and the run-time probe is the authority. `ORG_RATE_OVER_LIMIT` on the `period` field reports that the proposed period/regions would put the organization's scheduled checks-per-minute demand over its `maxChecksPerMinute` cap, so some executions would be skipped; it never blocks, precisely because an over-limit organization has to be able to edit its way back under the cap. Passive check types (heartbeat, email, mqtt-listen) are exempt from it. `LISTEN_PERIOD_TIGHT` on the `period` field of an `mqtt-listen` check reports a period shorter than three periods of its broker check: messages are recorded when the broker check runs, so a tight period alerts on one late run. |
| `warnings[].name` | string | yes | Field name the finding is about. |
| `warnings[].message` | string | yes | Human-readable message for this field. |
| `warnings[].severity` | string | no | How the finding should be treated. ABSENT MEANS `error`: the field was added after this shape shipped, and a producer that omits it is always reporting a blocking error. Only `error` findings make a validation response invalid; `warning` and `info` never block. One of: `error`, `warning`, `info`. |
| `warnings[].code` | string | no | Stable machine identifier for the rule that produced this finding (e.g. `SLUG_TAKEN`, `ORG_RATE_OVER_LIMIT`). Absent when the producer has no code to offer, in which case clients fall back to `name` + `message`. |
| `warnings[].rule` | string | no | The specific check-config rule behind an `INVALID_CONFIG` finding, for clients that translate the message (`required`: the field must be set). Absent when the rule has no identifier yet; fall back to `message`. One of: `required`. |

Variant `ValidateDocumentResponse`:

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `valid` | boolean | yes | True exactly when `issues` is empty. |
| `issues` | array of DocumentIssue | yes |  |
| `issues[].slug` | string | yes | The check the issue belongs to, or the literal "document" for a document-level problem (version, organization, secrets marker, empty checks list). |
| `issues[].field` | string | no | The offending property, in the document's own spelling — `regions`, `period`, `config.url`, `labels.tier`, `dependsOn`. |
| `issues[].code` | string | yes | Stable machine code. The closed set is `UNSUPPORTED_VERSION`, `MISSING_ORGANIZATION`, `INVALID_SECRETS_MARKER`, `EMPTY_CHECKS`, `MISSING_FIELD`, `INVALID_SLUG`, `DUPLICATE_SLUG`, `INTERNAL_NOT_WRITABLE`, `UNKNOWN_TYPE`, `INVALID_CONFIG`, `INLINED_CREDENTIAL`, `STATUS_FIELD_CONFLICT`, `INVALID_PERIOD`, `INVALID_LABEL`, `REGION_FORMAT`, `INVALID_PLACEMENT`, `INVALID_FAIL_QUORUM`, `INVALID_DEPENDS_ON`, `DEPENDENCY_CYCLE`, `UNRESOLVED_SECRET_REF`. Everything but the last is decidable offline, which is what `sp checks validate <file>` runs with no token and no network; `UNRESOLVED_SECRET_REF` needs the organization's own parameters and so is reported only here. |
| `issues[].message` | string | yes |  |
| `plan` | object | no | Present only with `?plan=true` (org admin) and only when a plan could be computed. It is the /apply dry run: `created=0 updated=0 deleted=0` with a non-zero `unchanged` is the machine-readable "this file matches the instance". |
| `plan.dryRun` | boolean | no |  |
| `plan.created` | integer | no |  |
| `plan.updated` | integer | no |  |
| `plan.unchanged` | integer | no |  |
| `plan.deleted` | integer | no |  |
| `plan.unmanaged` | integer | no |  |
| `plan.plan` | array of object | no |  |
| `plan.plan[].slug` | string | no |  |
| `plan.plan[].action` | string | no | One of: `create`, `update`, `unchanged`, `rename`, `delete`, `unmanaged`. |
| `plan.plan[].reason` | string | no |  |
| `plan.plan[].changes` | array of CheckFieldChange | no |  |
| `plan.plan[].changes[].field` | string | yes |  |
| `plan.plan[].changes[].from` | string | yes |  |
| `plan.plan[].changes[].to` | string | yes |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

A viewer posted a single check definition, or a non-admin asked for `?plan=true`.

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
