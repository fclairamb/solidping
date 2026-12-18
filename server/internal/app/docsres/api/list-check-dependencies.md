# List dependencies for a check

`GET /api/v1/orgs/{org}/checks/{check}/dependencies`

Returns the dependsOn (parents) and dependedOnBy (children) edges of the given check.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `check` | path | string | yes | Check uid or slug |

## Responses

### 200

Per-check dependencies

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | object | no |  |
| `data.dependsOn` | array of Dependency | no |  |
| `data.dependsOn[].uid` | string (uuid) | yes |  |
| `data.dependsOn[].parentCheck` | CheckRef | yes |  |
| `data.dependsOn[].parentCheck.uid` | string (uuid) | yes |  |
| `data.dependsOn[].parentCheck.slug` | string | yes |  |
| `data.dependsOn[].parentCheck.name` | string | yes |  |
| `data.dependsOn[].childCheck` | CheckRef | yes |  |
| `data.dependsOn[].childCheck.uid` | string (uuid) | yes |  |
| `data.dependsOn[].childCheck.slug` | string | yes |  |
| `data.dependsOn[].childCheck.name` | string | yes |  |
| `data.dependsOn[].kind` | string | yes | One of: `hard`, `soft`. |
| `data.dependsOn[].description` | string | no |  |
| `data.dependedOnBy` | array of Dependency | no |  |
| `data.dependedOnBy[].uid` | string (uuid) | yes |  |
| `data.dependedOnBy[].parentCheck` | CheckRef | yes |  |
| `data.dependedOnBy[].parentCheck.uid` | string (uuid) | yes |  |
| `data.dependedOnBy[].parentCheck.slug` | string | yes |  |
| `data.dependedOnBy[].parentCheck.name` | string | yes |  |
| `data.dependedOnBy[].childCheck` | CheckRef | yes |  |
| `data.dependedOnBy[].childCheck.uid` | string (uuid) | yes |  |
| `data.dependedOnBy[].childCheck.slug` | string | yes |  |
| `data.dependedOnBy[].childCheck.name` | string | yes |  |
| `data.dependedOnBy[].kind` | string | yes | One of: `hard`, `soft`. |
| `data.dependedOnBy[].description` | string | no |  |
| `data.warnings` | array of DependencyWarning | no | Soft configuration lint over this check's hard `dependsOn` edges. Advisory only — never a validation error, and never a reason a write is rejected. Always present (possibly empty). |
| `data.warnings[].code` | string | no | One of: `CONFIRMATION_MARGIN_TOO_SHORT`. |
| `data.warnings[].dependencyUid` | string | no |  |
| `data.warnings[].parentCheck` | CheckRef | no |  |
| `data.warnings[].parentCheck.uid` | string (uuid) | yes |  |
| `data.warnings[].parentCheck.slug` | string | yes |  |
| `data.warnings[].parentCheck.name` | string | yes |  |
| `data.warnings[].childConfirmationSeconds` | integer | no | The child check's configured confirmation period, in seconds. |
| `data.warnings[].recommendedConfirmationSeconds` | integer | no | `parent.confirmation + parent.period + parent.timeoutOrDefault`, rounded up to whole seconds. |
| `data.warnings[].message` | string | no | English fallback text; localized clients key off `code` instead. |

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
