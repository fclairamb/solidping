# Bind a single channel to a check

`POST /api/v1/orgs/{org}/checks/{check}/channels/{connection}`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `check` | path | string | yes | Check uid or slug |
| `connection` | path | string (uuid) | yes | Channel (connection) uid |

## Responses

### 201

Channel bound to the check

### 400

Validation error

Body: an `Error` object (`title`, `code`, `detail`).

### 401

Authentication required

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
