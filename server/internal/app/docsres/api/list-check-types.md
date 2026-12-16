# List check types with server-level activation status

`GET /api/v1/check-types`

## Authentication

None, public endpoint.

## Responses

### 200

List of check types

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | array of CheckTypeInfo | no |  |
| `data[].type` | string | yes |  |
| `data[].description` | string | yes |  |
| `data[].labels` | array of string | yes |  |
| `data[].enabled` | boolean | yes |  |
| `data[].disabledReason` | string | no |  |
| `data[].advisory` | string | no | Message for an otherwise-enabled type whose availability still depends on something the org must satisfy — e.g. on a SaaS deployment, docker only runs when pinned to one of the org's private locations. Absent when there is nothing to say. |
| `data[].minPeriodSeconds` | integer | no |  |
| `data[].maxPeriodSeconds` | integer | no |  |
| `data[].defaultPeriodSeconds` | integer | no |  |
| `data[].supportsTunnel` | boolean | no | The type can run through a tunnel — an ssh or socks5 check, possibly chained (`tunnelCheckUid`). |
| `data[].supportsIpVersion` | boolean | no | The type honours the shared `ipVersion` key (auto/ipv4/ipv6). |
| `data[].supportsLocalSocket` | boolean | no | The type's config accepts a local Unix socket target in place of a host and port (e.g. `socket` for tcp). |
| `data[].localSocketOnServer` | boolean | no | This server's own workers accept a Unix socket target for the type: the type supports one, the server's `checkers.unix_socket_paths` allowlist is not empty and the deployment is not SaaS. A check pinned to private locations only may use a socket either way (the agent's allowlist decides). The allowed paths are never served. |
| `data[].excludedFromTally` | boolean | no | Synthetic or system-created type, not counted in the advertised check-type total. |
| `data[].secretFields` | array of string | no | Top-level config keys this type stores encrypted. Their values are never returned by a read, so a client must not echo them back when it preserves config keys its own form does not model. |
| `data[].targetFields` | array of string | no | Config keys that decide where this type's secrets go (the URL, the host and port, the tunnel reference). Browser-sealed secrets carry a binding to the digest of these fields, and the agent refuses them once one changes. |
