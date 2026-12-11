---
sidebar_position: 99
title: Leaving SolidPing
description: Take your checks, channels, maintenance windows and status pages out of SolidPing, as one plain file or as a ready-to-use Gatus config.
---

# Leaving SolidPing

Knowing you can leave makes it easier to come in. Everything you configured in
SolidPing comes out as one plain file, and your checks also come out as a
ready-to-use [Gatus](https://github.com/TwiN/gatus) configuration. Neither needs
an AI assistant or any code.

## Export everything

```bash
sp checks export --all-kinds --file solidping.yaml
```

This writes your checks, notification channels, maintenance windows and status
pages to a single YAML file (`--file solidping.json`, or `--format json`, for
JSON). The same document is available over the API, with an organization admin
token:

```bash
curl -s -H "Authorization: Bearer $TOKEN" \
  'https://your-instance/api/v1/orgs/myorg/export'
```

Secrets (passwords, API keys, tokens, private keys) are never written: the file
says `secrets: stripped`, and you re-enter them in the next tool. Monitoring
results and incident history are not part of the export. Read them from the
[REST API](/docs/api) (results, incidents) if you want to keep them.

## The file format

```yaml
version: 2
exportedAt: "2026-12-10T09:00:00Z"
organization: acme
secrets: stripped
defaults:               # values shared by most checks
  period: 1m
checks:
  - name: API
    slug: api
    type: http
    group: core
    period: 30s         # overrides the default
    config:
      url: https://api.acme.com/health
      method: GET
      expected_status: 200
      timeout: 10s
  - name: Database
    slug: database
    type: tcp
    disabled: true
    config:
      host: db.acme.com
      port: 5432
channels: []            # with --all-kinds
maintenanceWindows: []  # with --all-kinds
statusPages: []         # with --all-kinds
```

Each check has:

| Field | Meaning |
|---|---|
| `name`, `slug` | Display name, and the stable identifier (unique in the organization) |
| `type` | The check type: `http`, `tcp`, `udp`, `icmp`, `dns`, `ssl`, `domain`, `ssh`, `websocket`, `heartbeat`, and the others listed in [check types](/docs/features/check-types) |
| `config` | The type's settings. For network checks, `url` or `host` and `port` hold the target |
| `period` | How often the check runs, as a duration (`30s`, `5m`). Absent: the value under `defaults` |
| `group`, `labels` | The [check group](/docs/features/check-groups) and labels |
| `disabled` | `true` for a paused check |
| `regions` | Where the check runs, when pinned. Absent: the value under `defaults` |

A field missing from a check takes its value from the `defaults` block.

The settings of each type, with an example, are in
[check types](/docs/features/check-types). They are also served by the API:
`GET /api/v1/check-types` and the samples of each type.

### How it maps to other tools

Most uptime tools have the same core, so the fields above carry over directly:

| SolidPing | Gatus | Uptime Kuma | UptimeRobot |
|---|---|---|---|
| `http` check, `config.url` | endpoint `url: https://…` | HTTP(s) monitor | HTTP(s) monitor |
| `tcp` check, `host` + `port` | `url: tcp://host:port` | TCP Port monitor | Port monitor |
| `icmp` check, `host` | `url: icmp://host` | Ping monitor | Ping monitor |
| `dns` check, `host` + `record_type` | `dns:` block | DNS monitor | DNS monitor |
| `heartbeat` check | `external-endpoints:` | Push monitor | Heartbeat monitor |
| `ssl` check | `[CERTIFICATE_EXPIRATION]` condition | certificate expiry notification | SSL expiry alerts |
| `period` | `interval` | Heartbeat Interval | Monitoring interval |
| `group` | `group` | Group monitor | (none) |
| `expected_status` / `expected_status_codes` | `[STATUS]` condition | Accepted Status Codes | (none) |
| `body_expect` | `[BODY] == pat(*text*)` | HTTP(s) Keyword monitor | Keyword monitor |

## Export to Gatus

Gatus is configured by a single file, so it is a complete way out:

```bash
sp checks export --format gatus --file config.yaml
```

The file is a Gatus `config.yaml` you can start Gatus with as is. The mapping is
the [Gatus importer](./from-gatus.md)'s, in reverse:

| SolidPing check | Gatus endpoint |
|---|---|
| `http` | `url`, `method`, `body`, `headers`, `client.timeout`, `client.insecure` (`verifySsl: false`), `client.ignore-redirect` (`followRedirects: false`) |
| expected status | `[STATUS] == 200`, `[STATUS] == any(…)`, or `[STATUS] >= 200` and `< 300` for `2XX` (the default) |
| body must contain / must not contain | `[BODY] == pat(*text*)` / `[BODY] != pat(*text*)` |
| JSONPath assertions (`eq`, `neq`, `gt`, `gte`, `lt`, `lte`, `exists`, `not_exists`) | `[BODY].path …` and `has([BODY].path)` conditions |
| `tcp` (`tls` on) | `tcp://host:port` (`tls://host:port`) with `[CONNECTED] == true` |
| `udp`, `icmp`, `ssh`, `websocket` | `udp://`, `icmp://`, `ssh://`, `ws(s)://` with `[CONNECTED] == true` |
| `dns` | a `dns:` block, the nameserver as `url`, `[DNS_RCODE] == NOERROR` |
| `ssl` | `tls://host:443` with `[CERTIFICATE_EXPIRATION] > <critical days>` |
| `domain` | `https://domain` with `[DOMAIN_EXPIRATION] > <threshold>`, at least every 5 minutes |
| `heartbeat` | an `external-endpoints:` entry |
| `name`, `group`, `period`, `disabled` | `name`, `group`, `interval`, `enabled: false` |

What Gatus cannot express is left out, and listed in comments at the top of the
file, check by check, so nothing goes missing silently:

- **Other check types** (browser, JavaScript, databases, mail servers…) have no
  Gatus endpoint and are skipped.
- **Regular expressions** become `pat()` globs when they are plain text with
  wildcards, and are dropped otherwise. So are `OR` assertion groups and
  case-insensitive assertions: Gatus ANDs its conditions.
- **Secrets**: a heartbeat becomes an external endpoint with the token
  `CHANGE-ME`, and SSH credentials are left empty. Fill them in.
- **Notification channels, status pages and maintenance windows** are not
  converted: set up Gatus `alerting:`, `ui:` and `maintenance:` yourself.
- A **DNS check on the system resolver** queries `8.8.8.8`, since Gatus needs an
  explicit resolver.

## Uptime Kuma and the rest

There is no direct Uptime Kuma export: Uptime Kuma 2.x has no backup import any
more, so writing to it means driving its internal API. Use the file above and
the mapping table to recreate the monitors, or give the file to any AI
assistant, or read your checks live through the [MCP server](/docs/features/mcp)
(`list_checks`, `get_check`).
