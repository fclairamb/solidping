# Download the evidence pack of a period

`GET /api/v1/orgs/{org}/evidence-pack`

Org admin only. Streams a zip with what an auditor asks for over a period (ISO 27001 A.5.18, A.5.24 to A.5.27, A.5.30, A.8.15, A.8.16, A.8.32): `README.html`, `availability.html`, `incidents.csv`, `incidents.html`, `postmortems/<incident-uid>.md`, `audit-log.csv` (the audit log export), `changes.csv`, `inventory.csv`, `access-review.csv` and, last, `manifest.json` with the size and SHA-256 of every other file. `from` is inclusive and `to` exclusive (clamped to now), at most 366 days apart. Check targets are sanitized (userinfo removed, query values replaced with `REDACTED`) and configs are never included. The inventory and the access review are a snapshot at generation time. Generating a pack is recorded as an `org.evidence_pack.generated` event with the file hashes. Exempt from the request timeout; a failure after the first byte aborts the response and the manifest is then missing.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `from` | query | string | yes | Start of the period (RFC 3339 timestamp or plain date), inclusive |
| `to` | query | string | yes | End of the period (RFC 3339 timestamp or plain date), exclusive, clamped to now |
| `timezone` | query | string | no | IANA time zone that reads plain dates and labels the period (default UTC) |

## Responses

### 200

The evidence pack, as a zip attachment

Content type: `application/zip`

Type: `string (binary)`

### 400

Missing or invalid `from`, `to` or `timezone`, `from` not before `to`, or a period over 366 days

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
