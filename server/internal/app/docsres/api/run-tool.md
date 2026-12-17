# Run one check once, anonymously

`POST /api/v1/tools/run`

Runs an `http` (GET), `ssl`, `dns` or `tcp` check once against a public target and returns the normalised result. Nothing is stored. Disabled (404) unless `SP_TOOLS_ENABLED=true` (system parameter `tools.enabled`). Every run goes through an egress guard that refuses private, loopback, link-local and reserved addresses, whatever `SP_EGRESS_ALLOW_PRIVATE` says, as well as the instance's own hosts. Limits: 10 runs a minute and 100 a day per client IP, 16 runs in flight server-wide, 10 s per run, 5 redirects for `http`. A result is cached 60 s per (type, target, options). Error codes: `INVALID_TARGET` (400), `TARGET_NOT_ALLOWED` (403), `RESOLVE_FAILED` (422), `RATE_LIMITED` (429), `SERVICE_BUSY` (503, with `Retry-After`), `TIMEOUT` (504).

## Authentication

None, public endpoint.

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `type` | string | yes | One of: `http`, `ssl`, `dns`, `tcp`. |
| `target` | string | yes | `http`: a URL (`https://` is assumed without a scheme). `ssl`: `host`, `host:port` or a URL (port 443 by default). `tcp`: `host:port`, port 1 to 65535. `dns`: a domain name. Example: `"https://example.com"`. |
| `options` | object | no |  |
| `options.record` | string | no | DNS record type (dns only) One of: `A`, `AAAA`, `CNAME`, `MX`, `TXT`, `NS`, `CAA`. Default: `"A"`. |

## Responses

### 200

The run's result

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `type` | string | yes | One of: `http`, `ssl`, `dns`, `tcp`. |
| `target` | string | yes | The normalised target (a URL for http, host:port for ssl and tcp, the name for dns) |
| `status` | string | yes | The check status (up, down, warning, error) |
| `durationMs` | integer (int64) | yes |  |
| `checkedAt` | string (date-time) | yes |  |
| `region` | string | no | Region of the node that ran the check. |
| `cached` | boolean | yes | True when the result was served from the 60 s cache. |
| `details` | object | yes | Per type. `http`: statusCode, finalUrl, redirects, responseTimeMs, httpProtocol, certNotAfter and certDaysLeft over HTTPS. `ssl`: issuer, subject, notBefore, notAfter, daysLeft, sans, chainValid, tlsVersion. `dns`: record, records. `tcp`: connected, connectTimeMs. `error` carries the failure reason when there is one. |
| `monitor` | object | yes |  |
| `monitor.checkType` | string | yes |  |
| `monitor.query` | string | yes | Query string for the dashboard's /checks/new form, to monitor this target. Example: `"checkName=example.com&checkType=http&httpUrl=https%3A%2F%2Fexample.com"`. |

### 400

Invalid JSON body or target (`VALIDATION_ERROR`, `INVALID_TARGET`)

Body: an `Error` object (`title`, `code`, `detail`).

### 403

The target is not allowed (`TARGET_NOT_ALLOWED`)

Body: an `Error` object (`title`, `code`, `detail`).

### 404

Resource not found

Body: an `Error` object (`title`, `code`, `detail`).

### 422

The target name could not be resolved (`RESOLVE_FAILED`)

Body: an `Error` object (`title`, `code`, `detail`).

### 429

Per-IP limit reached (`RATE_LIMITED`)

Body: an `Error` object (`title`, `code`, `detail`).

### 503

Too many runs in flight (`SERVICE_BUSY`)

Body: an `Error` object (`title`, `code`, `detail`).

### 504

The target did not answer in time (`TIMEOUT`)

Body: an `Error` object (`title`, `code`, `detail`).
