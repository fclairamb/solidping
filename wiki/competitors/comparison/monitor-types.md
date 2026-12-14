# Uptime Monitoring Comparison — Monitor Types

| Monitor Type | BetterStack | UptimeRobot | Pingdom | StatusCake | Checkly | Healthchecks.io | Uptime Kuma | Gatus | Pulsetic | SolidPing |
|--------------|-------------|-------------|---------|------------|---------|-----------------|-------------|-------|----------|-----------|
| **HTTP/HTTPS** | ✅ | ✅ | ✅ | ✅ | ✅ | ❌ | ✅ | ✅ | ✅ | ✅ |
| **Keyword monitoring** | ✅ | ✅ | ✅ | ✅ | ✅ (assertions) | ❌ | ✅ | ✅ (conditions) | ✅ (string) | ✅ (string + regex) |
| **JSON body validation** | ❌ | ❌ | ❌ | ❌ | ✅ (assertions) | ❌ | ✅ (JSONPath) | ✅ (JSONPath) | ❌ | ✅ (JSONPath) |
| **Ping (ICMP)** | ✅ | ✅ | ✅ | ✅ | ❌ | ❌ | ✅ | ✅ | ✅ | ✅ |
| **TCP port** | ✅ | ✅ | ✅ | ✅ | ❌ | ❌ | ✅ | ✅ | ✅ | ✅ |
| **UDP port** | ❌ | ✅ | ✅ | ❌ | ❌ | ❌ | ❌ | ❌ | ❌ | ✅ |
| **DNS** | ✅ | ✅ | ✅ | ✅ | ❌ | ❌ | ✅ | ✅ | ❌ | ✅ |
| **SMTP** | ✅ | ❌ | ✅ | ✅ | ❌ | ❌ | ✅ | ✅ (STARTTLS) | ❌ | ✅ |
| **SSH** | ❌ | ❌ | ❌ | ✅ | ❌ | ❌ | ❌ | ✅ | ❌ | ✅ |
| **POP3/IMAP** | ✅ | ❌ | ✅ | ❌ | ❌ | ❌ | ❌ | ✅ (STARTTLS) | ❌ | ✅ |
| **WebSocket** | ❌ | ❌ | ❌ | ❌ | ❌ | ❌ | ✅ | ✅ | ❌ | ✅ |
| **Heartbeat/Cron** | ✅ | ✅ (Pro) | ❌ | ✅ (all plans) | ✅ | ✅ (core) | ✅ | ✅ (external endpoints) | ✅ | ✅ |
| **SSL certificate** | ✅ | ✅ | ✅ | ✅ | ❌ | ❌ | ✅ | ✅ | ✅ | ✅ |
| **Domain expiration** | ✅ | ✅ | ✅ | ✅ | ❌ | ❌ | ✅ (v2.1) | ❌ | ✅ | ✅ (RDAP, WHOIS fallback) |
| **FTP / SFTP** | ❌ | ❌ | ❌ | ❌ | ❌ | ❌ | ✅ (SFTP only) | ❌ | ❌ | ✅ |
| **gRPC** | ❌ | ❌ | ❌ | ❌ | ❌ | ❌ | ✅ | ✅ | ❌ | ✅ |
| **Playwright/Browser** | ✅ | ❌ | ✅ (Transaction) | ❌ | ✅ (core) | ❌ | ✅ (real-browser, Chromium) | ❌ | ❌ (screenshots only) | ✅ (chromedp) |
| **Page speed** | ❌ | ❌ | ✅ | ✅ | ❌ | ❌ | ❌ | ❌ | ⚠️ (RUM, not synthetic) | ❌ |
| **Server monitoring** | ❌ | ❌ | ❌ | ✅ (Linux) | ❌ | ❌ | ❌ | ❌ | ❌ | ❌ |
| **Docker container** | ❌ | ❌ | ❌ | ❌ | ❌ | ❌ | ✅ | ❌ | ❌ | ✅ |
| **Database (Postgres/MySQL/MSSQL/Oracle/Mongo/Redis)** | ❌ | ❌ | ❌ | ❌ | ❌ | ❌ | ✅ (6 engines + RADIUS) | ❌ | ❌ | ✅ (6 engines) |
| **Message queues (Kafka/RabbitMQ/MQTT)** | ❌ | ❌ | ❌ | ❌ | ❌ | ❌ | ✅ | ❌ | ❌ | ✅ |
| **SNMP** | ❌ | ❌ | ❌ | ❌ | ❌ | ❌ | ✅ | ❌ | ❌ | ✅ |
| **Game server** | ❌ | ❌ | ❌ | ❌ | ❌ | ❌ | ✅ | ❌ | ❌ | ✅ (A2S + Minecraft) |
| **Email inbox (passive, JMAP)** | ❌ | ❌ | ❌ | ❌ | ❌ | ❌ | ❌ | ❌ | ❌ | ✅ |
| **Custom JS check** | ❌ | ❌ | ❌ | ❌ | ✅ (Playwright) | ❌ | ❌ | ❌ | ❌ | ✅ (sandboxed JS) |
| **Pushed result from your own script (success / failure)** | ✅ (`/fail`) | ❓ | ❌ | ❓ | ❓ | ✅ (`/fail`) | ✅ (`?status=down`) | ✅ (`success=false`) | ❓ | ✅ (heartbeat `?status=down`) |
| **Runs your own script or executable** | ⚠️ Playwright script only | ❓ | ❓ | ❓ | ✅ (JS / Playwright) | ❌ (push only) | ❌ (no such type) | ⚠️ remote command over SSH | ❓ | ✅ check plugins (`exec`, Nagios `check_*`, JS), operator-installed |
| **Cron exit codes** | ✅ (exit code in the path) | ❌ | ❌ | ❌ | ❌ | ✅ (`/<uuid>/<exit-code>`) | ❌ | ❌ | ❌ | ⚠️ start / success / fail via `?status=`, no numeric exit code |
| **Real User Monitoring (RUM)** | ❌ | ❌ | ✅ | ❌ | ❌ | ❌ | ❌ | ❌ | ✅ (CWV + JS errors) | ❌ |
| **Third-party status page (dependency)** | ❌ | ❌ | ❌ | ❌ | ❌ | ❌ | ❌ | ❌ | ✅ **4,300+ providers** | ✅ ~40 in catalog + custom URL (14 formats) |

**Most Comprehensive**: SolidPing (46 check types). Uptime Kuma is second with 34 selector entries (see [uptime-kuma.md](../uptime-kuma.md)), not the 14 this wiki carried until 2026-11-29: its column above was corrected the same day (SMTP, SFTP, browser, databases, message queues, SNMP). Gatus heartbeats (external endpoints with `heartbeat.interval`) were corrected too.

> **How the SolidPing number is derived (updated 2026-11-29).** Since batch
> 2026-10-12 the count is registry-driven: `checkerdef.AdvertisedCheckTypeCount()`
> counts the registered types minus those flagged `ExcludedFromTally` (`sleep`,
> a testing type, and `private-location`, which is system-created).
> `TestAdvertisedCheckTypeCountInDocs` fails the build when `README.md` or
> `solidping-docs/` quote another number. Raw constants for a quick check:
>
> ```bash
> grep -rhoE 'CheckType = "[a-z0-9_-]+"' \
>   server/internal/checkers/checkerdef/*.go | wc -l   # -> 48, minus 2 = 46
> ```
>
> The number has been 32, 38, 40, 43 and now 46 (`systemd` and `host` among the additions) within seven months. This wiki is
> not covered by the test, so re-derive it at publish time rather than quoting
> this page from memory.

> **Rows corrected 2026-11-29.**
> - *Third-party status page*: the `vendor-status` value had been written in the
>   BetterStack column (commit `1a392ec73`). It is SolidPing's.
> - *External script* (Gatus alone at ✅) mixed two things, now two rows.
>   *Pushed result from your own script*: Gatus external endpoints are pushed
>   (`POST /api/v1/endpoints/{key}/external?success=`), and any heartbeat that
>   takes a failure signal does the same.
>   *Runs your own script or executable*: SolidPing has check plugins since
>   v0.39.0 (`solidping-docs/docs/features/plugins.md`). The operator installs a plugin
>   folder under `SP_PLUGINS_DIR`, on the server or on a private-location agent.
>   Protocols: `js` (sandboxed), `exec` (long-lived process, JSON-RPC over
>   stdin/stdout), `nagios` (a `check_*` script, exit code 0 / 1 / 2 / 3 mapped to
>   up / warning / down / error, perfdata to metrics) and `http`. A check config
>   can never name a command. Gatus only runs a command on a remote host through
>   an `ssh://` endpoint (`[STATUS]` is its exit code). Uptime Kuma has no such
>   entry in its 2.5.12 selector.
>   ❓ = not checked that day. The BetterStack cells come from
>   [betterstack/platform.md](../betterstack/platform.md).
> - *Cron exit codes*: the SolidPing heartbeat takes `?status=running|up|down|error`
>   (`server/internal/handlers/heartbeat/service.go`), not a numeric exit code.
>   The Nagios plugin exit code is a pull-side check, not a cron ping, so it is
>   not counted here.

**Best Free**: UptimeRobot (8 types, 50 free monitors) for SaaS; SolidPing for self-hosted (unlimited)

**Most Flexible Conditions**: Gatus (JSONPath, conditions, pushed external endpoints), Checkly (full Playwright assertions), SolidPing (sandboxed JS)

**Enterprise Features**: Pingdom (Transaction monitoring, RUM)

**The column SolidPing covers with a smaller catalog**: dependency monitoring (`vendor-status`: about 40 providers in the catalog, or a custom URL in one of fourteen page formats, with component selection) — [Pulsetic](../pulsetic.md)
subscribes to 4,300+ third-party providers' own status pages and raises an alert when
*they* declare an incident. It is not a probe, which is exactly why no amount of protocol
breadth covers it: it answers "is it us or is it them?" before anyone opens a terminal.
Uptime Kuma has an open request for the same shape of feature
([#7688](https://github.com/louislam/uptime-kuma/issues/7688)).
