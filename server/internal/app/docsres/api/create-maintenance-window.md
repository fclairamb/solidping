# Create a maintenance window

`POST /api/v1/orgs/{org}/maintenance-windows`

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
| `slug` | string | no | Optional per-organization-unique manifest key. |
| `title` | string | yes |  |
| `description` | string | no |  |
| `startAt` | string (date-time) | yes |  |
| `endAt` | string (date-time) | yes |  |
| `recurrence` | string | no | One of: none, daily, weekly, monthly. |
| `recurrenceEnd` | string (date-time) | no |  |
| `statusPageUids` | array of string (uuid) | no | Status pages to publish the window on. Default empty (internal). Every uid must be a page of the organization, else VALIDATION_ERROR. |
| `notifySubscribers` | boolean | no | Mail the subscribers of the selected pages once, when the window is published. Pages added later are not notified; editing the dates does not re-notify. Default: `false`. |

## Responses

### 201

Maintenance window created

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string (uuid) | yes |  |
| `slug` | string | no | Optional per-organization-unique manifest key set by `sp apply`. |
| `managedBy` | string | no | Name of the `sp apply` manifest that owns this window. |
| `title` | string | yes |  |
| `description` | string | no |  |
| `startAt` | string (date-time) | yes |  |
| `endAt` | string (date-time) | yes |  |
| `recurrence` | string | yes | One of: none, daily, weekly, monthly. |
| `recurrenceEnd` | string (date-time) | no |  |
| `createdBy` | string | no |  |
| `statusPageUids` | array of string (uuid) | no | Status pages the window is published on (title, description and schedule become public there). Empty means internal. |
| `notifySubscribers` | boolean | no | Mail the subscribers of the selected pages once, when the window is published (not at start or end). |
| `subscribersNotifiedAt` | string (date-time) | no | When the one-shot notification was sent; absent until then. |
| `status` | string | yes | Server-computed lifecycle: active, upcoming, past. |
| `nextOccurrences` | array of MaintenanceWindowOccurrence | yes |  |
| `nextOccurrences[].startAt` | string (date-time) | yes |  |
| `nextOccurrences[].endAt` | string (date-time) | yes |  |
| `createdAt` | string (date-time) | yes |  |
| `updatedAt` | string (date-time) | yes |  |

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
