# Create monitoring check

`POST /api/v1/orgs/{org}/checks`

## Authentication

`Authorization: Bearer <token>`.

## Parameters

| Name | In | Type | Required | Description |
| --- | --- | --- | --- | --- |
| `org` | path | string | yes | Organization slug |

## Request body

Required.

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `reminderIntervalSeconds` | integer, nullable | no | Re-notify the check's channels every this many seconds while an incident stays open and unacknowledged (`incident.reminder`). `null` inherits the organization default, `0` turns reminders off, otherwise 900 to 86400 (15 minutes to 24 hours). Any other value is a `VALIDATION_ERROR`. Omit or send `null` to inherit the organization default. Example: `3600`. |
| `tracerouteOnFailure` | string | no | Per-check path-trace policy (see the Check schema). `inherit` puts the check back under the organization default. Omit to leave unchanged. One of: `inherit`, `on`, `off`. |
| `failQuorum` | one of string, integer | no | Multi-region quorum: how many of the check's regions must be failing, for the confirmation period, before the check is down and an incident opens. `default` is all regions for one or two regions and a majority for three or more; `all` keeps the per-result rule (any passing region resets the confirmation); `majority` is floor(N/2)+1; a whole number (1-100, clamped to the region count) is that many regions. Fewer failing regions than the quorum is a regional issue: the check reads `warning` and no incident opens. Accepted as a JSON string or number; a count is returned as a number. Ignored for passive checks, which have no regions. Example: `"majority"`. |
| `name` | string | no | Check name (auto-generated from URL if not provided) |
| `slug` | string | no | URL-friendly identifier (auto-generated from URL if not provided) |
| `description` | string | no | Optional documentation about the check. |
| `type` | string | no | Check type (auto-inferred from URL if not provided). Built-in check types are enumerated. A deployment may also accept and return plugin check types, always `x-` prefixed (e.g. `x-gopher`, spec 2026-10-17-05): they are not listed because they depend on the server's plugin directory and on the organization's agents, so a client must accept an unlisted `x-` value. One of: `http`, `tcp`, `icmp`, `dns`, `heartbeat`, `email`, `domain`, `ssl`, `smtp`, `udp`, `ssh`, `pop3`, `imap`, `websocket`, `postgresql`, `ftp`, `sftp`, `js`, `mysql`, `redis`, `mongodb`, `mssql`, `oracle`, `clickhouse`, `grpc`, `kafka`, `mqtt`, `mqtt-listen`, `a2s`, `minecraft`, `rabbitmq`, `snmp`, `docker`, `systemd`, `host`, `browser`, `freebox_line`, `dnsbl`, `sip`, `kubernetes`, `ntp`, `rdp`, `vnc`, `socks5`, `prometheus`, `private-location`, `crawl`, `health`, `vendor-status`, `sleep`. |
| `config` | object | yes | Check-specific configuration (e.g., url, port, timeout). HTTP checks additionally accept `verifySsl` and `followRedirects` (both booleans, default true), `httpVersion` ("1.1", "2" or "3"), `capture_failure_response` and `reuseConnections` (booleans, default false) — see the Check schema above for details. |
| `enabled` | boolean | no | Default: `true`. |
| `period` | string | no | Default: `"00:01:00"`. |
| `regions` | array of string | no | Explicit region slugs. A non-empty list pins the check to exactly these regions (placement `pinned`), as before. Omit to let the check be placed automatically. |
| `placement` | string | no | `pinned` or `auto`. Omitted: an explicit `regions` list means pinned; otherwise the check is placed automatically (unless the organization's own `default_regions` names a private location, which keeps the pinned default). `auto` with a non-empty `regions` is rejected. One of: `pinned`, `auto`. |
| `regionCount` | integer | no | Automatic placement: how many regions run the check. Default 2, capped by the number of eligible regions and by the organization's checks-per-minute limit — the response carries a `PLACEMENT_REGION_COUNT_REDUCED` warning when it was reduced. Implies `auto`. |
| `regionPool` | array of string | no | Automatic placement: restrict the candidates to these cloud region slugs (empty = any). Private (`@`) regions are refused. Implies `auto`. |
| `regionSpread` | string, nullable | no | Optional inter-region scheduling offset (e.g., "00:00:20"). Null (or omitted) uses the default of period ÷ region count. Must satisfy 0 <= regionSpread < period. |
| `checkGroupUid` | string (uuid) | no | Group to place this check in. |
| `escalationPolicyUid` | string (uuid) | no | Escalation policy to assign to this check. Omit or empty to inherit (group → org default → none). A zero-step policy makes the check explicitly silent. |
| `labels` | map of string | no | Key-value pairs for organizing checks. Example: `{"env":"prod","app":"api"}`. |
| `flappingWindowSeconds` | integer | no | Flapping (adaptive recovery) window in seconds. Outages within this rolling window accumulate the recovery backoff. 0 = off. Default: `21600`. |
| `degradedFailures` | integer | no | Degraded detection, failure rule: fires when this many of the last `degradedFailuresWindow` countable probes failed. 0 = off. Omit to store no value at all, which means "use the default" and keeps the check tracking that default if it ever changes. Rejected with `VALIDATION_ERROR` when it exceeds the EFFECTIVE window — the window in this same request if you sent one, the default of 60 otherwise — because "70 of 60" can never fire. Default: `5`. |
| `degradedFailuresWindow` | integer | no | Window of the failure rule, counted in countable probes (not seconds). Omit to store no value at all, which means "use the default". Rejected with `VALIDATION_ERROR` when it falls below the EFFECTIVE `degradedFailures` (this request's value if sent, the default of 5 otherwise); send both together to move the pair. Default: `60`. |
| `degradedSlow` | integer | no | Degraded detection, slow rule: fires when this many of the last `degradedSlowWindow` successful probes took longer than `slowThresholdMs`. 0 = off. Omit to store no value at all, which means "use the default". Rejected with `VALIDATION_ERROR` when it exceeds the EFFECTIVE `degradedSlowWindow` (this request's value if sent, the default of 6 otherwise). Default: `3`. |
| `degradedSlowWindow` | integer | no | Window of the slow rule, counted in countable probes. Omit to store no value at all, which means "use the default". Rejected with `VALIDATION_ERROR` when it falls below the EFFECTIVE `degradedSlow` (this request's value if sent, the default of 3 otherwise). Default: `6`. |
| `slowThresholdMs` | integer | no | Response time above which a successful probe counts as slow, in milliseconds. 0 = the slow rule is off. There is no auto-baselining; around 2x the observed p95 is the usual starting point. Default: `0`. |
| `degradedEnabled` | boolean | no | Whether degraded detection runs on this check. When false, degraded detection is not evaluated for this check. New checks are on; every check that predates the feature is off. Turning it off resolves the check's open degraded incident, if any. Default: `true`. |
| `flapBackoffFactor` | integer | no | Each flap multiplies the required recovery time by this factor. 1 = off (constant recovery). Default: `2`. |
| `maxRecoveryMultiplier` | integer | no | Cap: required recovery never exceeds this multiple of the base recovery period (also hard-capped at 30 minutes). Default: `8`. |

## Responses

### 201

Check created

Content type: `application/json`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `canEdit` | boolean | no | Whether the caller may edit the check: true for the user role and above, and for a viewer whose team has the edit right on the check's group or one of its parents. Absent where the answer does not depend on the caller (bulk and import responses). |
| `uid` | string (uuid) | no |  |
| `name` | string | no |  |
| `slug` | string | no |  |
| `description` | string | no | Optional documentation describing what this check monitors. |
| `type` | string | no | Check type. Built-in check types are enumerated. A deployment may also accept and return plugin check types, always `x-` prefixed (e.g. `x-gopher`, spec 2026-10-17-05): they are not listed because they depend on the server's plugin directory and on the organization's agents, so a client must accept an unlisted `x-` value. One of: `http`, `tcp`, `icmp`, `dns`, `heartbeat`, `email`, `domain`, `ssl`, `smtp`, `udp`, `ssh`, `pop3`, `imap`, `websocket`, `postgresql`, `ftp`, `sftp`, `js`, `mysql`, `redis`, `mongodb`, `mssql`, `oracle`, `clickhouse`, `grpc`, `kafka`, `mqtt`, `mqtt-listen`, `a2s`, `minecraft`, `rabbitmq`, `snmp`, `docker`, `systemd`, `host`, `browser`, `freebox_line`, `dnsbl`, `sip`, `kubernetes`, `ntp`, `rdp`, `vnc`, `socks5`, `prometheus`, `private-location`, `crawl`, `health`, `vendor-status`, `sleep`. |
| `config` | object | no | Check-specific configuration; the fields accepted depend on `type`. HTTP checks additionally accept `verifySsl` (boolean, default true — set false to skip TLS certificate verification), `followRedirects` (boolean, default true — set false to stop at the first response instead of following redirects), `redirectHostPolicy` (string, default "any" — "same-host" refuses any followed redirect hop whose host differs from the previous hop's, failing the check instead of following it; an unknown value is a VALIDATION_ERROR), `expectedFinalUrl` (string — absolute http(s) URL the redirect chain must end on, compared after lowercasing scheme and host, dropping default ports and the fragment, and making an empty path "/"; path and query are exact. A mismatch fails the check with the actual URL in `final_url`. Rejected with `followRedirects: false`, or with `redirectHostPolicy` "same-host" and a host different from `url`), `httpVersion` (string, default "1.1" and omitted at default — "2" forces HTTP/2, h2 over TLS or h2c with prior knowledge over http://; "3" forces HTTP/3 over QUIC with no TCP fallback; a response over another version fails the check; any other value, and "3" on a check with `tunnelCheckUid`, is a VALIDATION_ERROR; results record the negotiated protocol as `http_protocol` and the Alt-Svc header as `alt_svc`), `headerAssertions` (assertion tree over response headers; a leaf's `path` is the header name, operators eq, neq, contains, not_contains, regex, exists, not_exists) and `capture_failure_response` (boolean, default false — when true a FAILING execution keeps what the probe received: status line, redacted response headers and a 16 KiB-capped body, stored on the incident it opens as `details.failureResponse`. Opt-in because a response body can contain PII; never exposed on a status page) and `reuseConnections` (boolean, default false — when true the probe keeps its connection open between executions instead of opening a fresh one, after re-resolving the host; the connection is replaced at least every 10 minutes and after any failed probe. Only for GET and HEAD, not with `unix_socket` or an SSH tunnel, and only with a period of at most 90s). SSL checks accept `requirePostQuantum` (boolean, default false — when true the result is `warning` instead of `up` if the TLS handshake does not negotiate a post-quantum key exchange such as X25519MLKEM768; the output always reports `keyExchange` and `postQuantum`) and `requirePostQuantumCertificate` (boolean, default false — same, when a presented certificate is not signed with ML-DSA; no public CA issues such certificates yet). See wiki/conventions/checker-config.md for the full per-type field reference. |
| `targetHost` | string, nullable | no | Derived, read-time-only host this check probes: the config's `host` field when present, else the hostname parsed from `url`, else `target`; null when none apply (e.g. heartbeat/email passive checks). Not stored — renaming a host in a check's config moves it to a different value on the next read. Use `?sort=targetHost` on the list endpoint to order checks by it. |
| `warnings` | array of ValidationErrorField | no | Advisory notes attached to a SUCCESSFUL create or update — the check was written and will run. Today the only one is "you pinned `ipVersion: ipv6` in a region whose live workers report no IPv6 egress". Absent on read paths. |
| `warnings[].name` | string | yes | Field name the finding is about. |
| `warnings[].message` | string | yes | Human-readable message for this field. |
| `warnings[].severity` | string | no | How the finding should be treated. ABSENT MEANS `error`: the field was added after this shape shipped, and a producer that omits it is always reporting a blocking error. Only `error` findings make a validation response invalid; `warning` and `info` never block. One of: `error`, `warning`, `info`. |
| `warnings[].code` | string | no | Stable machine identifier for the rule that produced this finding (e.g. `SLUG_TAKEN`, `ORG_RATE_OVER_LIMIT`). Absent when the producer has no code to offer, in which case clients fall back to `name` + `message`. |
| `warnings[].rule` | string | no | The specific check-config rule behind an `INVALID_CONFIG` finding, for clients that translate the message (`required`: the field must be set). Absent when the rule has no identifier yet; fall back to `message`. One of: `required`. |
| `regionWarnings` | array of ValidationErrorField | no | Detail responses only (GET of one check), recomputed on every read: why the check does not run in some of its regions right now. Today `REGION_NO_PLUGIN`, a plugin-type check in a region whose live workers did not load the plugin. Absent when there is none. |
| `regionWarnings[].name` | string | yes | Field name the finding is about. |
| `regionWarnings[].message` | string | yes | Human-readable message for this field. |
| `regionWarnings[].severity` | string | no | How the finding should be treated. ABSENT MEANS `error`: the field was added after this shape shipped, and a producer that omits it is always reporting a blocking error. Only `error` findings make a validation response invalid; `warning` and `info` never block. One of: `error`, `warning`, `info`. |
| `regionWarnings[].code` | string | no | Stable machine identifier for the rule that produced this finding (e.g. `SLUG_TAKEN`, `ORG_RATE_OVER_LIMIT`). Absent when the producer has no code to offer, in which case clients fall back to `name` + `message`. |
| `regionWarnings[].rule` | string | no | The specific check-config rule behind an `INVALID_CONFIG` finding, for clients that translate the message (`required`: the field must be set). Absent when the rule has no identifier yet; fall back to `message`. One of: `required`. |
| `enabled` | boolean | no |  |
| `internal` | boolean | no | Whether this check is internal (hidden from default listings). READ-ONLY: `internal` marks server-created plumbing (worker self-stat checks) and is what exempts a check from `maxChecks`, from the checks-per-minute demand figure and from the per-org execution rate limit. A create, update, upsert or import that carries it is refused with a `VALIDATION_ERROR` naming the field. |
| `period` | string | no | Interval duration (e.g., "00:01:00" for 1 minute) |
| `regions` | array of string | no | Region slugs the check runs from. For a pinned check, the user's explicit list (never moved). For an automatically placed check, the CURRENT placement, chosen by the scheduler and rewritten when one of its regions goes dark (spec 2026-09-25-06). A private location is `@<slug>`. |
| `placement` | string | no | Placement intent. `pinned`: `regions` is an explicit list and never moves — if its region goes dark the check goes `stale`. `auto`: the scheduler places the check on `regionCount` healthy regions (candidates: the org default regions, then the system default regions, then every other declared region, filtered by `regionPool` and the regions' capabilities) and moves it off a region that goes dark. Private locations are pinned-only. One of: `pinned`, `auto`. |
| `regionCount` | integer, nullable | no | Automatic placement only — how many regions run the check. Null for a pinned check. |
| `regionPool` | array of string, nullable | no | Automatic placement only — the cloud region slugs the scheduler may choose from. Absent or empty: any cloud region. |
| `regionSpread` | string, nullable | no | Optional inter-region scheduling offset (e.g., "00:00:20"). Every selected region runs the check at the full period; this staggers their phases. Null uses the default of period ÷ region count. Must satisfy 0 <= regionSpread < period. |
| `checkGroupUid` | string (uuid), nullable | no | Group this check belongs to, or null. |
| `escalationPolicyUid` | string (uuid), nullable | no | Escalation policy assigned directly to this check. When null, the check inherits its group's policy, then the org default, then none (resolved once at incident-open). Assigning a zero-step policy is the "explicitly silent" convention. |
| `labels` | map of string | no | Key-value pairs for organizing and filtering checks. Example: `{"env":"prod","app":"api"}`. |
| `status` | string | no | The derived check status, which respects the confirmation and recovery periods: "validating" is a failure seen but not yet confirmed, "warning" is up with something to report, and "stale" ("No data") means the newest real result, across every region, is older than max(3 × period, 5 min) — the check has stopped being measured, whatever the cause. Stale is neither up nor down: it never opens, resolves or notifies an incident. One of: `created`, `up`, `down`, `validating`, `degraded`, `warning`, `stale`, `unknown`. |
| `statusChangedAt` | string (date-time) | no | When the check entered its current status. Omitted until the first transition. |
| `lastResultAt` | string (date-time) | no | Execution time of the newest REAL result (up, down, timeout, error, warning) across every region — never a created, running or abandoned placeholder. Omitted for a check that never produced one. |
| `staleThresholdSeconds` | integer | no | max(3 × period, 5 min) in seconds: how long the check may go without a real result before it becomes `stale`. |
| `regionFreshness` | array of RegionFreshness | no | Newest real result per region (only with with=region_freshness). Lists every region that produced one inside the raw retention plus every configured region that did not. |
| `regionFreshness[].region` | string | no | Region slug, "" for results that carry no region. |
| `regionFreshness[].lastResultAt` | string (date-time), nullable | no | Newest real raw result from this region; null for a configured region with none inside the raw retention (about a day). |
| `regionFreshness[].stale` | boolean | no | True when lastResultAt is older than staleThresholdSeconds, or missing. |
| `regionFreshness[].status` | string | no | The region's newest real reading (spec 2026-09-25-10). Kept for checks with two or more regions only; omitted otherwise. One of: `up`, `warning`, `down`, `timeout`, `error`. |
| `regionFreshness[].statusSince` | string (date-time) | no | When the region last crossed between failing (down, timeout, error) and passing (up, warning). |
| `lastResult` | LastResult | no | Full last-execution result. Present only on the check DETAIL response (GET/POST/PUT/PATCH by uid/slug) — the detail page renders output, metrics, and the SSL-chain card from these fields. List responses (GET /checks) use the slimmer LastResultListItem instead, which omits output/metrics: no list consumer (checks table, org dashboard, status dashboard) reads them, and they can be large (SSL cert chains, DNSBL details). |
| `lastResult.uid` | string (uuid) | no |  |
| `lastResult.status` | string | no | Result status, mirroring every value `resultStatusString` can return: `up` and `warning` both count as available (`warning` is "up, but something to report"), `degraded` only appears on aggregated rollup rows, `down`/`timeout`/`error` are genuine failures, `created` is an attempt that has not been executed yet, and `unknown` covers a missing or unrecognised raw status. `abandoned` is server-minted by the abandoned-result reaper when nothing was ever reported for an attempt (a worker crashed, restarted, or lost its lease). It is terminal but is excluded from every availability calculation, so it must be rendered as a neutral "not counted" state, never as a failure. One of: `up`, `warning`, `degraded`, `down`, `timeout`, `error`, `created`, `abandoned`, `unknown`. |
| `lastResult.timestamp` | string (date-time) | no | When the check was executed. |
| `lastResult.durationMs` | number | no | Response time in milliseconds. |
| `lastResult.output` | object | no | Diagnostic output and error messages. |
| `lastResult.metrics` | object | no | Performance metrics. HTTP checks record the phase timings in milliseconds, each present only when that phase ran: dns_time_ms, connect_time_ms, tls_time_ms, ttfb_time_ms, download_time_ms (only when the body was read) and redirect_time_ms (only after a redirect). Phases describe the final hop of a redirect chain. Checks with `reuseConnections` also record connection_reused (1 when the probe rode a connection an earlier probe opened, so connect_time_ms and tls_time_ms are absent, 0 otherwise). |
| `lastStatusChange` | object, nullable | no | When the check's status last changed, and what it changed to (only included when with=last_status_change). This is the *derived* check status — the same value as the `status` field, which respects the confirmation and recovery periods and the flapping backoff — so a single unconfirmed failed probe does not reset the timer. Absent for checks that have never recorded a status transition: there is no fallback to the creation time and no fallback to the raw probe history. |
| `lastStatusChange.time` | string (date-time) | no | ISO 8601 timestamp of when the status change occurred. |
| `lastStatusChange.status` | string | no | The status that the check transitioned to. STALE means "no data": no real result for max(3 × period, 5 min). One of: `UP`, `DOWN`, `VALIDATING`, `WARNING`, `DEGRADED`, `CREATED`, `STALE`, `UNKNOWN`. |
| `reminderIntervalSeconds` | integer, nullable | no | Re-notify the check's channels every this many seconds while an incident stays open and unacknowledged (`incident.reminder`). `null` inherits the organization default, `0` turns reminders off, otherwise 900 to 86400 (15 minutes to 24 hours). Any other value is a `VALIDATION_ERROR`. Always present; `null` means the check inherits the organization default. Example: `3600`. |
| `tracerouteOnFailure` | string | no | Per-check path-trace policy. When a network-reachability failure (connect timeout, refusal, ICMP loss, TLS handshake stall) opens or reopens an incident for this check, an MTR-style traceroute is captured and attached. `inherit` defers to the organization default (itself on unless an admin turned it off); `on` and `off` decide for this check. Application-level failures (HTTP 5xx, keyword mismatch, certificate expiry) never trigger a trace, whatever this is set to. One of: `inherit`, `on`, `off`. Default: `"inherit"`. |
| `failQuorum` | one of string, integer | no | Multi-region quorum: how many of the check's regions must be failing, for the confirmation period, before the check is down and an incident opens. `default` is all regions for one or two regions and a majority for three or more; `all` keeps the per-result rule (any passing region resets the confirmation); `majority` is floor(N/2)+1; a whole number (1-100, clamped to the region count) is that many regions. Fewer failing regions than the quorum is a regional issue: the check reads `warning` and no incident opens. Accepted as a JSON string or number; a count is returned as a number. Ignored for passive checks, which have no regions. Example: `"majority"`. |
| `effectiveFailQuorum` | integer | no | What failQuorum resolves to for the check's current regions: how many of them must be failing, for the confirmation period, before the check is down. Omitted for passive checks (no regions). |
| `regionalIssue` | RegionalIssue | no | Present (check detail, `with=region_freshness`) while some, but fewer than the quorum, of the check's current regions are failing. The check is `warning` and no incident opens. Regions the check no longer runs in never count. |
| `regionalIssue.failingRegions` | array of string | yes |  |
| `regionalIssue.failQuorum` | integer | yes | The effective quorum. |
| `regionalIssue.regionCount` | integer | yes | The check's current region count. |
| `flappingWindowSeconds` | integer | no | Flapping (adaptive recovery) window. If a check flaps repeatedly within this rolling window, it must stay stable progressively longer before each auto-resolve. 0 = adaptive recovery off (constant recovery period). Default: `21600`. |
| `degradedFailures` | integer | no | Degraded detection, failure rule: fires when this many of the last `degradedFailuresWindow` countable probes failed. 0 = off. Always the RESOLVED value and never null: a check that never configured degraded detection stores no value, and this reports the default the check is actually running under. Default: `5`. |
| `degradedFailuresWindow` | integer | no | Window of the failure rule, counted in countable probes (not seconds). Always the resolved value, never null. Default: `60`. |
| `degradedSlow` | integer | no | Degraded detection, slow rule: fires when this many of the last `degradedSlowWindow` successful probes took longer than `slowThresholdMs`. 0 = off. Always the resolved value, never null. Default: `3`. |
| `degradedSlowWindow` | integer | no | Window of the slow rule, counted in countable probes. Always the resolved value, never null. Default: `6`. |
| `slowThresholdMs` | integer | no | Response time above which a successful probe counts as slow, in milliseconds. 0 = the slow rule is off. There is no auto-baselining; around 2x the observed p95 is the usual starting point. Default: `0`. |
| `degradedEnabled` | boolean | no | Whether degraded detection runs on this check. When false, degraded detection is not evaluated for this check. New checks are on; every check that predates the feature is off. Turning it off resolves the check's open degraded incident, if any. |
| `flapBackoffFactor` | integer | no | Each flap multiplies the required recovery time by this factor. 1 = off (constant recovery period). Default: `2`. |
| `maxRecoveryMultiplier` | integer | no | Cap on the adaptive recovery period: required recovery never exceeds this multiple of the base recovery period (also hard-capped at 30 minutes). Default: `8`. |
| `flapState` | object, nullable | no | Live adaptive-recovery (flapping) state — the effective, lazy-reset-aware counterpart of flappingWindowSeconds / flapBackoffFactor / maxRecoveryMultiplier above. Omitted when the flapping feature is off for this check, or when no flap state has accumulated (no outage yet, or the rolling window has since lapsed). |
| `flapState.flapCount` | integer | no | Number of outages counted inside the current rolling flapping window. 1 means the 2nd outage within the window — the first one that actually counts as a flap. |
| `flapState.lastOutageAt` | string (date-time) | no | Wall-clock of the most recent outage onset that counted against the window. |
| `flapState.effectiveRecoveryPeriodSeconds` | integer | no | Stability currently required before an open incident on this check auto-resolves, given flapCount. |
| `createdAt` | string (date-time) | no |  |
| `updatedAt` | string (date-time) | no |  |
| `scheduling` | CheckScheduling | no | Read-only scheduling telemetry, derived from the check's per-region scheduler jobs (max across regions). Present only on the check DETAIL response (GET by uid/slug) — never on list responses — and omitted until the check's first run produces a cost signal. |
| `scheduling.costEwmaMs` | number | yes | Smoothed execution cost in milliseconds (EWMA). |
| `scheduling.delayEwmaMs` | number | yes | Smoothed start lateness in milliseconds (EWMA, pure telemetry). |
| `scheduling.dutyCyclePct` | integer | yes | round(100 × costEwmaMs / period in ms) — the share of a runner slot this check permanently occupies. 100 means the check takes as long to run as its period (a full-time slot). |

### 400

Validation error (code VALIDATION_ERROR) — e.g. a period below the check type's minimum. Heavy types enforce a per-type floor (browser 60s, js 30s); every other type has a global 10s floor. Internal checks and the synthetic `sleep` type are exempt.

Body: an `Error` object (`title`, `code`, `detail`).

### 422

Validation error

Body: an `Error` object (`title`, `code`, `detail`).
