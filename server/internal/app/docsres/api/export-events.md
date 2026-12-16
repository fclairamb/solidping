# Export the audit log

`GET /api/v1/orgs/{org}/events/export`

Streams the organization's events over a period as a CSV or NDJSON attachment (ISO 27001 A.8.15), oldest first. Takes the same filters as the event list, with the same visibility rules (non-admins do not get the authentication family, IP addresses or user agents, and `sourceIp` is ignored for them). `since` is required and `until` defaults to now; the window is at most 366 days. The format comes from `format`, else from the `Accept` header (`text/csv`, `application/x-ndjson`). Each export is itself recorded as an `org.audit_log.exported` event. Exempt from the request timeout.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `format` | query | string | no | Output format (required unless the Accept header names one) One of: `csv`, `ndjson`. |
| `since` | query | string (date-time) | yes | Start of the period (RFC 3339) |
| `until` | query | string (date-time) | no | End of the period (RFC 3339), defaults to now |
| `type` | query | string | no | Filter by category (comma-separated family prefixes) |
| `eventType` | query | string | no | Filter by event type (comma-separated) |
| `actorUserUid` | query | string | no |  |
| `targetType` | query | string | no |  |
| `targetUid` | query | string | no |  |
| `target` | query | string | no | Target UID or part of its name |
| `sourceIp` | query | string | no | Filter by client address (admins and owners only) |

## Responses

### 200

The export, as an attachment

Content type: `text/csv`

Type: `string`

Content type: `application/x-ndjson`

Type: `string`

### 400

Missing or unknown format, missing since, or a window over 366 days

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
