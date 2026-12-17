# Get status badge for a check

`GET /api/v1/orgs/{org}/checks/{check}/badges/{format}`

Returns an SVG badge showing the check's current status. No authentication required.

## Authentication

None, public endpoint.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `check` | path | string | yes | Check UID or slug |
| `format` | path | string | yes | Badge format One of: `status`, `uptime`, `response-time`. |
| `period` | query | string | no | Time period for uptime calculation |
| `label` | query | string | no | Custom label for the badge |
| `style` | query | string | no | Badge style One of: `flat`, `flat-square`, `plastic`. |

## Responses

### 200

SVG badge image

Content type: `image/svg+xml`

Type: `string`

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
