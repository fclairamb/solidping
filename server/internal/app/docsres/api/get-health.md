# System health check

`GET /api/mgmt/health`

## Authentication

None, public endpoint.

## Responses

### 200

Health status

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `status` | string | no | One of: `ok`, `unhealthy`. |
| `node` | object | no |  |
| `node.role` | string | no |  |
| `node.region` | string | no |  |
| `fault` | string | no | Name of the structural database fault that made this node unhealthy (e.g. undefined_table). Present only with status "unhealthy", which is also served with HTTP 503; the node is shutting down because no retry can recover the condition. |

### 503

The node cannot serve: a structural database fault (the schema it needs is gone) was detected and the process is shutting down.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `status` | string | no | One of: `ok`, `unhealthy`. |
| `node` | object | no |  |
| `node.role` | string | no |  |
| `node.region` | string | no |  |
| `fault` | string | no | Name of the structural database fault that made this node unhealthy (e.g. undefined_table). Present only with status "unhealthy", which is also served with HTTP 503; the node is shutting down because no retry can recover the condition. |
