# Approve a membership request

`POST /api/v1/orgs/{org}/membership-requests/{uid}/approve`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `uid` | path | string (uuid) | yes | Membership request UID |

## Request body

Optional.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `role` | string | no | Role to grant the new member (default `user`). `viewer` is read-only and enforced as such: every state-changing request is refused with 403 FORBIDDEN — a viewer reads everything and changes nothing, except their own notification settings and their own API tokens. One of: `admin`, `user`, `viewer`. |

## Responses

### 200

Membership request approved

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

Resource conflict

Body: an `Error` object (`title`, `code`, `detail`).
