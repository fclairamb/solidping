# Dismiss a whole group of discovered checks

`DELETE /api/v1/orgs/{org}/discovery/checks`

Admin only. Soft-deletes every check in the given group (optionally scoped to one scan).

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |
| `group` | query | string | yes | The group (groupKey) to dismiss |
| `region` | query | string | no | Region the group was found from; empty (default) means the server itself |
| `jobUid` | query | string | no | Restrict the dismissal to one scan |

## Responses

### 204

Group dismissed

### 403

Permission denied

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).
