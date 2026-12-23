---
sidebar_position: 1
slug: /intro
title: Introduction
---

# Introduction to SolidPing

SolidPing is a **distributed monitoring platform** designed for checking the availability and performance of services across multiple protocols. It's built for teams who need reliable, self-hosted monitoring with minimal infrastructure requirements.

## Key Features

- **50 Check Types** - HTTP/HTTPS, TCP, UDP, ICMP, DNS, DNSBL, NTP, SSL, Domain, WebSocket, Prometheus, VNC, website crawl, health endpoint, vendor status page, headless browser, custom JS, heartbeat, databases (PostgreSQL, MySQL, Redis, MongoDB, MSSQL, Oracle, ClickHouse), email (SMTP, IMAP, POP3, and passive JMAP inbox), messaging (gRPC, Kafka, RabbitMQ, MQTT), SSH, SOCKS5 proxies, RDP, FTP, SFTP, SNMP, Docker, systemd units, host resources, Kubernetes, SIP, game servers (A2S, Minecraft, Pterodactyl panels), Freebox lines, and more
- **Distributed Workers & System Agents** - Execute checks from multiple locations and regions with lease-based job distribution; system agents cover regions over an outbound-only WebSocket, without any database exposure
- **Multi-Tenant Architecture** - Organization-scoped data isolation with role-based access control and TOTP two-factor authentication
- **Low Resource Footprint** - Single binary with PostgreSQL or SQLite as the only dependency
- **Sub-Minute Checks** - Run checks as frequently as every 5 seconds for critical services
- **Flexible Notifications** - Slack, Discord, Email, Webhooks, Google Chat, Mattermost, ntfy, Matrix, PagerDuty, Pushover, and Web Push
- **Smart Incident Management** - Adaptive thresholds, cooldown, dependency rollup, acknowledgment, snooze, and per-incident comments
- **On-Call & Escalation** - Rotation schedules with overrides and iCal feeds, plus multi-step escalation policies
- **Maintenance Windows** - One-time or recurring suppression of alerts during planned work
- **Public Status Pages** - Embeddable status dashboards with email subscribers and an Atom feed
- **JavaScript Scripting** - Custom monitoring logic for complex multi-step workflows
- **Credentials Encryption at Rest** - Envelope encryption with an out-of-band master key; secrets are never echoed back to the dashboard
- **Single Sign-On** - Sign in with Google, GitHub, GitLab, Microsoft, Slack, or Discord, or plug in your own provider over generic OIDC, SAML, or LDAP
- **MCP Server** - Expose checks, incidents, and status pages to AI assistants over the Model Context Protocol
- **Observability** - Sentry error tracking, Prometheus metrics, OpenTelemetry support
- **CLI Client** - Manage checks, incidents, and results from the terminal with the `sp` binary
- **Internationalized Dashboard** - Available in English, French, German, Spanish, Simplified Chinese, Russian, Polish, Japanese, Korean, Italian, Ukrainian, and Portuguese (Brazil and Portugal; a bare `pt` maps to Portugal). Add `?lang=fr` (or `en`, `de`, `es`, `zh`, `ru`, `pl`, `ja`, `ko`, `it`, `uk`, `pt-BR`, `pt-PT`) to any dashboard or status page URL to switch language

## Architecture Overview

SolidPing consists of four main components:

1. **Server** - The main application that handles the API, dashboard, and job scheduling
2. **Workers** - Check runners that connect **directly to the database** and claim jobs with `SELECT FOR UPDATE SKIP LOCKED` for lease-based distribution — reliable failover, no duplicate checks. The right fit when the runner lives next to PostgreSQL (same cluster or trusted network).
3. **System agents** - Check runners that serve the **same regions as workers** but hold **no database credentials at all**. An agent dials *out* to the server over a single outbound WebSocket and claims jobs through it, so you can run a region from another datacenter, cloud provider, or continent without exposing PostgreSQL there. Regions don't change — an agent is a drop-in replacement for a worker in any region.
4. **Database** - PostgreSQL (recommended for production) or SQLite (for simple setups)

```mermaid
flowchart LR
    Dashboard["Dashboard<br/>(React 19)"] --> Server["Server<br/>(Go)"]
    Server --> DB[("PostgreSQL<br/>or SQLite")]
    W1["Worker<br/>(US-East)"] --> DB
    W2["Worker<br/>(EU-West)"] --> DB
    A1["System agent<br/>(AP-Northeast)"] -. "outbound WebSocket" .-> Server
```

### System agents: an extra layer of security

System agents trade the direct database connection for a hardened, minimal protocol:

- **No inbound ports, no database access** — the agent only dials out; it has no HTTP server, no migrations, and no way to query your data.
- **Keys are generated on the agent, never by the server.** At enrollment (a one-time `spe_` token, seeded per region via `SP_SYSTEM_AGENT_ENROLLMENT_TOKENS` on the server) the agent creates its own Ed25519 identity locally and sends only the public key. After that there is no long-lived bearer credential to steal: every reconnection is signed, with timestamp and nonce checks to block replay.
- **Checks-only by construction.** The protocol is exactly *claim jobs / submit results*. The server scopes every claim server-side, and check credentials are re-encrypted (age/X25519) to the claiming agent at claim time — a compromised agent can see only the jobs it was handed.

It's the same binary: run it with `SP_NODE_ROLE=agent`, point `SP_AGENT_SERVER_URL` at your server, and pass the region's enrollment token. The same transport also powers customer-run [private locations](/features/private-locations), which monitor networks the platform can't reach at all. A private location can also be an Android phone, with the [Android agent app](/features/android-agent).

## Try the live demo

Before installing anything, you can look around a real SolidPing instance —
weeks of history across a real multi-region fleet, a status page, SLOs and an
escalation policy already firing:

**[https://solidping.io/demo](https://solidping.io/demo)**

That link signs you in on load — no form, no sign-up. You can create a check
and watch results arrive, and edit or delete the checks you created; everything
else is read-only. Your checks are cleaned up after an hour.

The demo is an optional feature of the server itself, **off by default**, so
your own install shows nothing of the sort until you turn it on — see
[Public Live Demo](/configuration#public-live-demo).

## Quick Start

The fastest way to get started is with Docker:

```bash
docker run --pull always -p 4000:4000 --name solidping --hostname solidping \
  -v solidping-data:/data \
  -e SP_ADMIN_PASSWORD='solidpass' \
  ghcr.io/fclairamb/solidping:latest
```

The image stores the SQLite database and uploaded blobs (org logos,
status-page assets, screenshots) under `/data`, so a single mounted volume is
enough. See [File Storage](/configuration/file-storage) for details and the
S3 alternative.

Then open [http://localhost:4000](http://localhost:4000) in your browser.

**First login:**
- Email: `admin@solidping.io`
- Password: the value of `SP_ADMIN_PASSWORD`
- Organization: `default`

Leave `SP_ADMIN_PASSWORD` out and SolidPing generates the password at the first
start and prints it once in the logs:
`docker logs solidping 2>&1 | grep "First login"`. Lost it? Restart with
`SP_ADMIN_PASSWORD` set. See [Password of the first admin](/configuration/authentication#password-of-the-first-admin).

:::warning First login sets a new password
The first password is only good for exactly one login. SolidPing takes you
straight to a "set a new password" screen, and the account can do nothing else
until you complete it.
:::

The same screen asks for your own email address (optional, and changeable later
from **Account > Profile**). You can also set `SP_ADMIN_EMAIL` before the first start. See [Changing an email address](/configuration/authentication#changing-an-email-address).

The `default` organization starts with about ten example checks: HTTP, DNS, SSL,
TCP and ping against public endpoints. They need no local service. They are
seeded once, so you can delete them. More examples, for every check type, are in
the **Load sample** picker of the new check form.

## Next Steps

- [Linux quick install](/installation/linux) - `curl -fsSL https://solidping.io/install.sh | sh`
- [Docker Installation](/installation/docker) - Recommended for most users
- [Configuration Guide](/configuration) - Environment variables and settings
- [Check Types](/features/check-types) - All 38 supported protocols and options
- [Notifications](/configuration/notifications) - Set up alerting channels
- [On-Call & Escalation](/features/on-call) - Rotation schedules and escalation policies
- [Maintenance Windows](/features/maintenance-windows) - Suppress alerts during planned work
- [MCP Server](/features/mcp) - Connect AI assistants to your monitoring data
- [CLI Client](/cli) - Drive SolidPing from the terminal
- [Terraform / OpenTofu](/terraform) - Manage checks, channels and status pages as code
