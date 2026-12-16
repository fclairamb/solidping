# Upload the organization logo

`POST /api/v1/orgs/{org}/logo`

Stores an uploaded image as the organization's logo and points `logoUrl` at its public URL. **Owner only.**

Accepted content types are `image/png`, `image/jpeg`, `image/webp`, `image/gif` and `image/svg+xml`, up to 1 MB. Anything else is a 422 VALIDATION_ERROR; an oversized body is a 413.

The content type is the one the client declares in the multipart part header — the bytes are never sniffed or checked against it. The declared value is clamped to the allowlist and is what gets stored and echoed back as `Content-Type`, so an SVG uploaded as `image/png` is stored and served as `image/png`. The serving rules below never assume the type is harmless, which is what makes that safe.

The resulting URL (`/pub/assets/{fileUid}`) is unsigned and stable, but authorized by the stored file's attachment topic: only a file attached under `organizations/{orgUid}/logo` is served there, and only while that file row is live — so replacing or clearing the logo un-publishes the previous image immediately. Uploaded SVGs are always served with `Content-Disposition: attachment` and `X-Content-Type-Options: nosniff` so they cannot execute as a document on the application's origin; they still render normally in an `img` element.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Request body

Required.

Content type: `multipart/form-data`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `logo` | string (binary) | yes |  |

## Responses

### 200

Updated organization profile

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string (uuid) | yes |  |
| `slug` | string | yes |  |
| `name` | string | yes |  |
| `logoUrl` | string, nullable | yes |  |

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 413

The uploaded logo exceeds 1 MB

Body: an `Error` object (`title`, `code`, `detail`).

### 422

Validation error

Body: an `Error` object (`title`, `code`, `detail`).
