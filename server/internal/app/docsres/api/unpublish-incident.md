# Unpublish this incident from a status page

`DELETE /api/v1/orgs/{org}/incidents/{incidentUid}/publications/{uid}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `incidentUid` | path | string (uuid) | yes | Incident UID. Distinct from IncidentUidPath, which is named `uid` — the publication sub-routes need both an incident UID and a publication UID in the same path, so the incident half is named explicitly. |
| `uid` | path | string (uuid) | yes | Incident publication UID |

## Responses

### 204

Publication removed from the page

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
