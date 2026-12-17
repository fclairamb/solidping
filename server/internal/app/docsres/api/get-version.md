# Get system version

`GET /api/mgmt/version`

## Authentication

None, public endpoint.

## Responses

### 200

Version information

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `version` | string | no |  |
| `commit` | string | no |  |
| `gitTime` | string | no |  |
| `uptimeSeconds` | integer (int64) | no | Seconds since this process started. Commit and gitTime fall back to "unknown" when the binary was built without ldflags. |
