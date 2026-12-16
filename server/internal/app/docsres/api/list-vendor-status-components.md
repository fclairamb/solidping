# List the components of a vendor status page

`POST /api/v1/orgs/{org}/checks/vendor-status/components`

Detects the status page format (Atlassian Statuspage v2, or a page hosted by Uptime.com, Instatus, Better Stack, Status.io, UptimeRobot or Statuspal, or a self-hosted Gatus, Cachet, Uptime Kuma, Google Cloud or AWS) through the egress guard and returns its components (group headers left out), with the detected `format` and, for the formats that need one, the `pageSlug`. The check form stores both in the check config so a run does not detect them again. Used by the vendor-status check form.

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
| `url` | string | yes |  |

## Responses

### 200

The components

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of object | yes |  |
| `data[].id` | string | yes |  |
| `data[].name` | string | yes |  |
| `data[].group` | string | no |  |
| `format` | string | yes | The detected status page format. One of: `statuspage`, `uptime-com`, `instatus`, `better-stack`. |
| `pageSlug` | string | no | The Uptime.com page slug, set for the uptime-com format only. |

### 400

Invalid URL

### 502

The status page is in no supported format (Statuspage v2, Uptime.com, Instatus, Better Stack)
