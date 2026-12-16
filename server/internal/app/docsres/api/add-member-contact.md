# Pre-provision an unverified paging contact for a member

`POST /api/v1/orgs/{org}/members/{uid}/contacts`

Lets an admin add a phone or WhatsApp contact for another member, in UNVERIFIED state. The contact becomes pageable only after its owner completes the normal verification round-trip — an admin can never create or flip a contact to verified. Other contact types are refused.

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | Member UID |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `type` | string | yes | One of: `phone`, `whatsapp`. |
| `value` | string | yes | E.164 number (e.g. +15551234567) |
| `label` | string | no |  |

## Responses

### 201

The created (unverified) contact

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `uid` | string (uuid) | yes |  |
| `userUid` | string (uuid) | yes |  |
| `type` | string | yes |  |
| `label` | string | no |  |
| `verified` | boolean | yes | Always false — an admin can never create a verified contact. |

### 400

Validation error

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

### 409

The member already has that contact
