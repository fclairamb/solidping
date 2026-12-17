# Rate-limit and concurrency introspection

`GET /api/mgmt/limits`

Returns the server's rate-limit and concurrency configuration together with the calling client's live counters (remaining tokens, in-flight requests), the resolved caller IP and which bucket ("ip" or "token") the caller's traffic is accounted against. Public, no authentication.

## Authentication

None, public endpoint.

## Responses

### 200

Rate-limit and concurrency state for the caller

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `rateLimit` | LimitsRateLimit | yes | Rate-limit section of the limits response. |
| `rateLimit.enabled` | boolean | yes |  |
| `rateLimit.requestsPerMinute` | integer | no |  |
| `rateLimit.burst` | integer | no |  |
| `rateLimit.callerRemaining` | number (double) | no | Tokens remaining in the caller's bucket. Present only when rate limiting is enabled. |
| `concurrency` | LimitsConcurrency | yes | Concurrency section of the limits response. |
| `concurrency.enabled` | boolean | yes |  |
| `concurrency.max` | integer | no |  |
| `concurrency.callerInFlight` | integer | no | In-flight requests for the caller. Present only when concurrency limiting is enabled. |
| `callerIp` | string | yes | Client IP the limiter resolved for this request (respecting trusted proxies). |
| `callerBucket` | string | yes | Which bucket the caller's traffic is accounted against — "ip" or "token". |
