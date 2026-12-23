<div align="center">

<img src="https://raw.githubusercontent.com/solidping/solidping/main/res/logo_256.png" alt="SolidPing" width="120">

# SolidPing

**Distributed, self-hostable uptime monitoring.**
50 check types, multi-region workers, private agents, status pages,
incidents and on-call escalation, in a single Go binary.

[![Discord](https://img.shields.io/badge/Discord-join%20the%20community-5865F2?style=for-the-badge&logo=discord&logoColor=white)](https://discord.gg/sdEQSynua8)
[![Docs](https://img.shields.io/badge/docs-docs.solidping.io-informational?style=for-the-badge&logo=readthedocs&logoColor=white)](https://docs.solidping.io/)
[![Website](https://img.shields.io/badge/hosted-www.solidping.io-2ea44f?style=for-the-badge&logo=icloud&logoColor=white)](https://www.solidping.io)

[![Build](https://img.shields.io/github/actions/workflow/status/solidping/solidping/ci.yml?branch=main&label=build&logo=github)](https://github.com/solidping/solidping/actions/workflows/ci.yml)
[![Coverage](https://codecov.io/gh/solidping/solidping/graph/badge.svg)](https://codecov.io/gh/solidping/solidping)
[![Release](https://img.shields.io/github/v/release/solidping/solidping?label=release&logo=github)](https://github.com/solidping/solidping/releases/latest)
[![Go](https://img.shields.io/github/go-mod/go-version/solidping/solidping?filename=server%2Fgo.mod&logo=go)](https://github.com/solidping/solidping/blob/main/server/go.mod)
[![Go Reference](https://pkg.go.dev/badge/github.com/solidping/solidping/server.svg)](https://pkg.go.dev/github.com/solidping/solidping/server)
[![License](https://img.shields.io/github/license/solidping/solidping?color=blue)](LICENSE)
[![OpenSSF Best Practices](https://www.bestpractices.dev/projects/17405/badge)](https://www.bestpractices.dev/projects/17405)

<p align="center">
  <a href="https://docs.solidping.io/tour"><b>Tour</b></a> ·
  <a href="https://status.solidping.io">Status</a> ·
  <a href="https://github.com/solidping/solidping/releases/latest">Releases</a> ·
  <a href="https://github.com/solidping/solidping/pkgs/container/solidping">Container</a> ·
  <a href="https://docs.solidping.io/changelog">Changelog</a> ·
  <a href="https://github.com/solidping/solidping/issues">Issues</a> ·
  <a href="https://github.com/solidping/solidping/discussions">Discussions</a> ·
  <a href="https://discord.gg/sdEQSynua8"><b>Discord</b></a> ·
  <a href="https://app.slack.com/t/solidping/join/KrZm7v8PkWB">Slack</a>
</p>

<img src="res/screenshots/dashboard.png" alt="The SolidPing dashboard: all systems operational, check uptime at a glance" width="900">

</div>

## 🚀 Quick start

One command, one open port, and you are monitoring:

```bash
docker run --pull always -p 4000:4000 --name solidping --hostname solidping -v solidping-data:/data \
  -e SP_ADMIN_PASSWORD='solidpass' ghcr.io/fclairamb/solidping
```

> [!IMPORTANT]
> - Open **http://localhost:4000** in your browser
> - Initial email: `admin@solidping.io`
> - Password: `solidpass` — or what you set on `SP_ADMIN_PASSWORD`
> - You will be asked to pick a new password on first login

<details>
<summary><strong>Behind the flags, and running it in production</strong> (password fallback, compose, secrets, encryption key)</summary>

- `--pull always` fetches the latest release: without it, Docker reuses any `latest` image already on the machine, however old.
- `--hostname` is required: the worker name comes from it and must match `^[a-z][a-z0-9-]{2,20}$` (or set `SP_NODE_NAME`).
- Data (SQLite database and uploads) lives in `/data`, so keep the volume.
- For production, use PostgreSQL: add `-e SP_DB_TYPE=postgres -e SP_DB_URL='postgresql://user:pass@host:5432/solidping'`. Migrations run on first boot.

Without `SP_ADMIN_PASSWORD`, the server generates a password and prints it once at the first start (`docker logs solidping 2>&1 | grep "First login"`). Lost it? Restart with `SP_ADMIN_PASSWORD` set: it replaces the password as long as it has not been changed yet.

With PostgreSQL and persistent volumes, from a clone of this repository ([`docker-compose.yml`](docker-compose.yml), no default credential):

```bash
echo "POSTGRES_PASSWORD=$(openssl rand -hex 24)" > .env
echo "SP_ADMIN_PASSWORD=solidpass" >> .env
docker compose up -d
```

Then sign in as `admin@solidping.io` with that password. Leave `SP_ADMIN_PASSWORD` out and the password is generated instead: `docker compose logs solidping | grep "First login"`.

Stored secrets are encrypted out of the box: on first start the server
generates a master key at `/data/encryption.key` and encrypts any existing
plaintext credentials in place (an upgrade does the same). Back the key file
up apart from the database — losing it loses the encrypted secrets
([security docs](https://docs.solidping.io/configuration/security)). The key
sits in the same volume as the SQLite DB, so this protects a database dump
or backup, not the theft of the whole volume: where that is in scope, supply
`SP_ENCRYPTION_MASTER_KEY` (or an external key file) instead, and to opt out
set both `SP_ENCRYPTION_GENERATE_KEY=false` and `SP_ENCRYPTION_MASTER_KEY_FILE=`.
A Postgres install still needs a persistent `/data` for the generated key (or
an explicit key).

Every other setting is an `SP_` environment variable, all optional: see the [configuration docs](https://docs.solidping.io/configuration/).

Prefer someone else runs it? [www.solidping.io](https://www.solidping.io), no card needed.

</details>

### 📜 No Docker? One line

```bash
curl -fsSL https://solidping.io/install.sh | sh
```

## 📦 Install it your way

A single Go binary means SolidPing runs pretty much anywhere — pick the channel you already use:

### Containers

- [Docker Compose](https://docs.solidping.io/installation/docker-compose)
- Kubernetes — [Helm chart](deploy/helm/solidping), [guide](https://docs.solidping.io/installation/kubernetes)

### Package managers

Signed repositories at [pkg.solidping.io](https://github.com/solidping/packages), details in the [Linux guide](https://docs.solidping.io/installation/linux).

**Debian, Ubuntu**

```sh
sudo install -d -m 0755 /etc/apt/keyrings
sudo curl -fsSL -o /etc/apt/keyrings/solidping.gpg https://pkg.solidping.io/solidping.gpg
echo "deb [signed-by=/etc/apt/keyrings/solidping.gpg] https://pkg.solidping.io/deb stable main" | sudo tee /etc/apt/sources.list.d/solidping.list
sudo apt update
sudo apt install solidping
sudo systemctl enable --now solidping
```

**Fedora, RHEL, Rocky, AlmaLinux**

```sh
sudo curl -fsSL -o /etc/yum.repos.d/solidping.repo https://pkg.solidping.io/solidping.repo
sudo dnf install solidping
sudo systemctl enable --now solidping
```

**openSUSE**

```sh
sudo rpm --import https://pkg.solidping.io/solidping.asc
sudo zypper addrepo https://pkg.solidping.io/solidping.repo
sudo zypper install solidping
sudo systemctl enable --now solidping
```

**Alpine**

```sh
sudo wget -O /etc/apk/keys/solidping-packages.rsa.pub https://pkg.solidping.io/solidping-packages.rsa.pub
echo "https://pkg.solidping.io/apk" | sudo tee -a /etc/apk/repositories
sudo apk update
sudo apk add solidping
sudo rc-update add solidping
sudo rc-service solidping start
```

**Arch**

```sh
curl -fsSL https://pkg.solidping.io/solidping-arch.gpg | sudo pacman-key --add -
sudo pacman-key --lsign-key 57503231B9BC8463C99BC31087F4C87E46723C31
echo -e "[solidping]\nServer = https://pkg.solidping.io/arch/$arch" | sudo tee -a /etc/pacman.conf
sudo pacman -Sy solidping-bin
sudo systemctl enable --now solidping
```

**Homebrew (macOS, Linux)**

```sh
brew install solidping/tap/solidping
```

**Nix**

```sh
nix run github:solidping/nur-packages#solidping -- serve
```

([NUR](https://github.com/solidping/nur-packages))

**Windows, winget**

```powershell
winget install fclairamb.SolidPing
```

**Windows, Scoop**

```powershell
scoop bucket add solidping https://github.com/solidping/scoop-bucket
scoop install solidping
```

**Windows, Chocolatey** ([package](https://community.chocolatey.org/packages/solidping))

```powershell
choco install solidping
```

### Plain binary

> [!TIP]
> Every release publishes prebuilt, checksummed binaries for all platforms — find them all on the [releases page](https://github.com/solidping/solidping/releases/latest).

- Linux — [guide](https://docs.solidping.io/installation/linux)
- macOS — [guide](https://docs.solidping.io/installation/macos)
- Windows — [guide](https://docs.solidping.io/installation/windows)
- FreeBSD — [guide](https://docs.solidping.io/installation/freebsd)

### No server at all

> [!TIP]
> Don't want to run anything? We host it for you at **[www.solidping.io](https://www.solidping.io)** — no card needed.

### Platforms & app stores

- DigitalOcean — [one-click deploy](https://cloud.digitalocean.com/apps/new?repo=https://github.com/solidping/solidping/tree/main) ([guide](https://docs.solidping.io/installation/digitalocean))
- Railway, Fly.io, Coolify, CasaOS, YunoHost — [installation guides](https://docs.solidping.io/installation/railway)
- TrueNAS, Unraid, Home Assistant, Dokploy, Easypanel, openmediavault, Portainer, DietPi — [app stores and one-click platforms](https://docs.solidping.io/installation/app-stores)

## ✨ Highlights

- **50 check types** — from a plain ping to PostgreSQL, Kafka, Kubernetes workloads and headless-browser flows ([full list below](#-check-types)).
- **Monitor from where your users are** — run workers in multiple regions, and private agents behind NAT for hosts the internet cannot reach.
- **More than pings** — incidents with timelines, on-call escalation, maintenance windows, and status pages with custom domains.
- **Config as code** — a [Terraform provider](https://docs.solidping.io/terraform), an [Ansible collection](https://docs.solidping.io/ansible), a CLI, and [SDKs](https://docs.solidping.io/sdks) in four languages.
- **AI-friendly** — the built-in [MCP server](https://docs.solidping.io/features/mcp) lets your coding agent create checks, read incidents and diagnose failures.
- **One binary, zero dependencies** — SQLite by default, PostgreSQL when you grow. No Node, no Redis, no sidecars.
- **Migrating?** Bring your monitors from [Uptime Kuma](https://docs.solidping.io/features/migrate/from-uptime-kuma), [Gatus](https://docs.solidping.io/features/migrate/from-gatus), [UptimeRobot](https://docs.solidping.io/features/migrate/from-uptimerobot) or [Better Stack](https://docs.solidping.io/features/migrate/from-better-stack) — from Uptime Kuma it is one command: `sp checks import --from uptime-kuma-db ./kuma.db --apply`.

## 📚 Documentation

- **[The Tour](https://docs.solidping.io/tour)** — what SolidPing looks like, in 5 minutes
- **[Installation](https://docs.solidping.io/category/installation)** — Linux, macOS, Windows, FreeBSD, Docker, Compose, Kubernetes, app stores
- **[Configuration](https://docs.solidping.io/configuration)** — every `SP_` environment variable, PostgreSQL, reverse proxies
- **[Check types](https://docs.solidping.io/features/check-types)** — the 50 checks and their options
- **[Status pages](https://docs.solidping.io/features/status-pages), [incidents](https://docs.solidping.io/features/incidents), [on-call](https://docs.solidping.io/features/on-call)**
- **[Private locations & multi-region workers](https://docs.solidping.io/features/private-locations)**
- **[REST API](https://docs.solidping.io/api) & [OpenAPI explorer](https://solidping.io/openapi)**
- **[CLI](https://docs.solidping.io/cli)** — the `sp` command line
- **[Terraform](https://docs.solidping.io/terraform), [Ansible](https://docs.solidping.io/ansible), [SDKs](https://docs.solidping.io/sdks)** — config as code
- **[AI agents](https://docs.solidping.io/features/mcp)** — built-in MCP server: create checks, read incidents, diagnose failures
- **[Migration guides](https://docs.solidping.io/features/migrate/)** — Uptime Kuma, Gatus, UptimeRobot, Better Stack
- **[Vision](VISION.md)** — what SolidPing is, what it is not, and who it is for

## 🖥️ Screenshots

| Checks list | New-check form | Check detail |
|:---:|:---:|:---:|
| <img src="https://raw.githubusercontent.com/solidping/solidping/main/res/screenshots/checks-list.png" alt="Checks list in the SolidPing dashboard" width="270"> | <img src="https://raw.githubusercontent.com/solidping/solidping/main/res/screenshots/check-form.png" alt="New-check form, filled in" width="270"> | <img src="https://raw.githubusercontent.com/solidping/solidping/main/res/screenshots/check-detail.png" alt="Check detail page with response-time history" width="270"> |

https://github.com/user-attachments/assets/fe207622-7957-4e85-8a3c-d33281799f4b

<sub>From <code>docker run</code> to the first result in 41 seconds, recorded from a real server with <code>make showcase</code>. <a href="https://docs.solidping.io/tour">The Tour page</a> has the same cut if the player does not load.</sub>

## 🧩 Check types

| Check | Type | What it checks |
|---|---|---|
| [HTTP/HTTPS](https://docs.solidping.io/features/check-types#httphttps) | `http` | Status codes, body, JSON and header assertions, timing breakdown |
| [TCP](https://docs.solidping.io/features/check-types#tcp) | `tcp` | Port connectivity, optional send/expect payload |
| [UDP](https://docs.solidping.io/features/check-types#udp) | `udp` | Port reachability, optional send/expect payload |
| [ICMP](https://docs.solidping.io/features/check-types#icmp-ping) | `icmp` | Ping |
| [DNS](https://docs.solidping.io/features/check-types#dns) | `dns` | Record resolution |
| [WebSocket](https://docs.solidping.io/features/check-types#websocket) | `websocket` | Connection handshake |
| [RDP](https://docs.solidping.io/features/check-types#rdp-remote-desktop) | `rdp` | RDP negotiation, optional authenticated logon |
| [VNC](https://docs.solidping.io/features/check-types#vnc) | `vnc` | RFB handshake and authentication |
| [Website crawl](https://docs.solidping.io/features/check-types#website-crawl) | `crawl` | Broken links, mixed content, sitemap errors |
| [Application health](https://docs.solidping.io/features/check-types#application-health) | `health` | Health endpoint, reported per component |
| [Vendor status page](https://docs.solidping.io/features/check-types#vendor-status) | `vendor-status` | Outages reported by a vendor's status page |
| [SSL/TLS](https://docs.solidping.io/features/check-types#ssltls-certificate) | `ssl` | Certificate validity and expiration |
| [Domain](https://docs.solidping.io/features/check-types#domain-expiration) | `domain` | Domain expiration (WHOIS/RDAP) |
| [DNSBL](https://docs.solidping.io/features/check-types#dnsbl-dns-blocklist) | `dnsbl` | DNS blocklist membership |
| [PostgreSQL](https://docs.solidping.io/features/check-types#postgresql) | `postgresql` | Connection and query |
| [MySQL/MariaDB](https://docs.solidping.io/features/check-types#mysql--mariadb) | `mysql` | Connection and query |
| [MongoDB](https://docs.solidping.io/features/check-types#mongodb) | `mongodb` | Ping command |
| [Redis](https://docs.solidping.io/features/check-types#redis) | `redis` | PING command |
| [MSSQL](https://docs.solidping.io/features/check-types#microsoft-sql-server) | `mssql` | Connection and query |
| [Oracle](https://docs.solidping.io/features/check-types#oracle-database) | `oracle` | Connection and query |
| [ClickHouse](https://docs.solidping.io/features/check-types#clickhouse) | `clickhouse` | Connection and query |
| [SMTP](https://docs.solidping.io/features/check-types#smtp) | `smtp` | Connectivity, STARTTLS, AUTH, optional real probe email |
| [IMAP](https://docs.solidping.io/features/check-types#imap) | `imap` | Server availability |
| [POP3](https://docs.solidping.io/features/check-types#pop3) | `pop3` | Server availability |
| [Email reception](https://docs.solidping.io/features/check-types#email-reception-passive-inbox) | `email` | A known message reaches an inbox (JMAP) |
| [SSH](https://docs.solidping.io/features/check-types#ssh) | `ssh` | Server availability |
| [SOCKS5](https://docs.solidping.io/features/check-types#socks5) | `socks5` | Proxy handshake, authentication and CONNECT; usable as a tunnel |
| [FTP](https://docs.solidping.io/features/check-types#ftp) | `ftp` | Server availability |
| [SFTP](https://docs.solidping.io/features/check-types#sftp) | `sftp` | Server availability |
| [gRPC](https://docs.solidping.io/features/check-types#grpc) | `grpc` | Service health |
| [Kafka](https://docs.solidping.io/features/check-types#kafka) | `kafka` | Broker connectivity |
| [RabbitMQ](https://docs.solidping.io/features/check-types#rabbitmq) | `rabbitmq` | Broker connectivity |
| [MQTT](https://docs.solidping.io/features/check-types#mqtt) | `mqtt` | Broker connectivity |
| [MQTT listening](https://docs.solidping.io/features/check-types#mqtt-listening) | `mqtt-listen` | Passive: alerts when a topic stays silent |
| [SIP](https://docs.solidping.io/features/check-types#sip-voip) | `sip` | VoIP server OPTIONS ping |
| [NTP](https://docs.solidping.io/features/check-types#ntp-time-server) | `ntp` | Reachability and clock drift |
| [SNMP](https://docs.solidping.io/features/check-types#snmp) | `snmp` | Device monitoring |
| [Docker](https://docs.solidping.io/features/check-types#docker) | `docker` | Container health |
| [LAN scan](https://docs.solidping.io/features/check-types#lan-scan) | `lan-scan` | Lists the hosts and open ports of a network range |
| [systemd](https://docs.solidping.io/features/check-types#systemd) | `systemd` | State of a systemd unit (active/running) |
| [Host resources](https://docs.solidping.io/features/check-types#host) | `host` | Disk, memory and CPU usage of the host |
| [Kubernetes](https://docs.solidping.io/features/check-types#kubernetes-workload-replica-health) | `kubernetes` | Workload replica health |
| [A2S](https://docs.solidping.io/features/check-types#a2s-game-server-source--steam) | `a2s` | Source / Steam game server query |
| [Minecraft](https://docs.solidping.io/features/check-types#minecraft) | `minecraft` | Java and Bedrock server query |
| [Pterodactyl](https://docs.solidping.io/features/check-types#pterodactyl) | `pterodactyl` | Game server panel: lists its servers, watches their state and usage |
| [Freebox line](https://docs.solidping.io/features/check-types#freebox-line-xdsl--ftth) | `freebox_line` | xDSL/FTTH line quality |
| [Prometheus](https://docs.solidping.io/features/check-types#prometheus-metric) | `prometheus` | Thresholds on a scraped metric |
| [Heartbeat](https://docs.solidping.io/features/check-types#heartbeat) | `heartbeat` | Passive: alerts when pings stop (cron jobs, CI) |
| [JavaScript](https://docs.solidping.io/features/javascript-checks) | `js` | Sandboxed scripts: multi-step API flows, logins, aggregation |
| [Browser](https://docs.solidping.io/features/check-types#browser) | `browser` | Headless Chrome: full render, screenshots |

## 💡 Inspiration

- [Uptime Kuma](https://github.com/louislam/uptime-kuma): a self-hosted monitor that is easy to run ([migration guide](https://docs.solidping.io/features/migrate/from-uptime-kuma)).
- [Better Stack](https://betterstack.com): incidents, on-call escalation and status pages in one product ([migration guide](https://docs.solidping.io/features/migrate/from-better-stack)).
- [Gatus](https://github.com/TwiN/gatus): checks defined as configuration ([migration guide](https://docs.solidping.io/features/migrate/from-gatus)).
- [UptimeRobot](https://uptimerobot.com): fast onboarding, one URL and you are monitoring ([migration guide](https://docs.solidping.io/features/migrate/from-uptimerobot)).
- [Healthchecks.io](https://healthchecks.io): heartbeat monitoring for cron jobs.
- [Checkly](https://www.checklyhq.com): scripted API and browser checks.

## 🔗 Related repositories

The project spans these repositories, all under the same maintainer:

- [terraform-provider-solidping](https://github.com/fclairamb/terraform-provider-solidping) — Terraform / OpenTofu provider
- [ansible-collection-solidping](https://github.com/fclairamb/ansible-collection-solidping) — Ansible collection
- [solidping-python](https://github.com/solidping/python), [solidping-typescript](https://github.com/solidping/typescript), [solidping-php](https://github.com/solidping/php) — official SDKs (the Go client is [`server/pkg/client`](server/pkg/client))
- [solidping-plugin](https://github.com/fclairamb/solidping-plugin) — plugin for Codex and Claude Code (MCP)
- [solidping-raycast](https://github.com/fclairamb/solidping-raycast) — [Raycast extension](https://www.raycast.com/solidping/solidping): search checks, handle incidents, menu bar status
- [solidping-packages](https://github.com/solidping/packages), [solidping-arch](https://github.com/fclairamb/solidping-arch) — signed apt / dnf / zypper / apk and pacman repositories
- [homebrew-tap](https://github.com/solidping/homebrew-tap), [scoop-bucket](https://github.com/solidping/scoop-bucket), [nur-packages](https://github.com/solidping/nur-packages), [chocolatey-packages](https://github.com/solidping/chocolatey-packages) — Homebrew, Scoop, Nix and Chocolatey packaging

## 🤝 Contributing

Bug reports, ideas and use cases are welcome, in [issues](https://github.com/solidping/solidping/issues) or
[discussions](https://github.com/solidping/solidping/discussions) — and the community lives on [Discord](https://discord.gg/sdEQSynua8): come say hi before writing code.
Before contributing, read [`CONTRIBUTING.md`](CONTRIBUTING.md): most changes are made by the maintainer from the issue. Found a security issue? See [`SECURITY.md`](SECURITY.md) rather than opening a public issue.

## ⭐ Star history

<a href="https://www.star-history.com/?repos=solidping%2Fsolidping&type=date&legend=top-left">
 <picture>
   <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/chart?repos=solidping/solidping&type=date&theme=dark&legend=top-left" />
   <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/chart?repos=solidping/solidping&type=date&legend=top-left" />
   <img alt="Star History Chart" src="https://api.star-history.com/chart?repos=solidping/solidping&type=date&legend=top-left" />
 </picture>
</a>

## ⚖️ License

AGPL-3.0 - See [LICENSE](LICENSE).
