# List the crawl reports of a check

`GET /api/v1/orgs/{org}/checks/{checkUid}/crawl-reports`

The full findings report of the last 5 finished crawl runs, newest first. Each entry carries a short-lived signed `downloadUrl` to the report JSON: `{"findings": [{type, url, source, status, error, fingerprint}], "pagesCrawled", "incomplete"}`. The result of a run names its report in `output.reportFileUid`.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `checkUid` | path | string | yes | Check UID (UUID) or slug |

## Responses

### 200

The reports, newest first

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of CrawlReport | yes |  |
| `data[].uid` | string (uuid) | yes |  |
| `data[].kind` | string | no | One of: `crawl-report`. |
| `data[].name` | string | yes |  |
| `data[].mimeType` | string | yes |  |
| `data[].size` | integer (int64) | yes |  |
| `data[].downloadUrl` | string | yes | RELATIVE, short-lived signed URL (`/pub/files/<uid>?exp=…&sig=…`). |
| `data[].createdAt` | string (date-time) | yes |  |
| `data[].capturedAt` | string (date-time) | no |  |
| `data[].checkUid` | string (uuid) | no |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
