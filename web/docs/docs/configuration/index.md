---
sidebar_position: 1
title: Overview
---

# Configuration

SolidPing is configured primarily through environment variables. All environment variables use the `SP_` prefix. Configuration uses hierarchical precedence: **Environment variables** > `config.local.yml` > `config.yml` > defaults.

## Configuration Methods

1. **Environment Variables** - Recommended for Docker and production
2. **Configuration File** - `config.yml` in the working directory (with `config.local.yml` for local overrides)
3. **Command Line** - Some options can be passed via CLI flags

## Quick Reference

### Essential Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_DB_TYPE` | `sqlite` | Database type: `postgres`, `sqlite`, `sqlite-memory` |
| `SP_DB_URL` | - | PostgreSQL connection string |
| `SP_DB_DIR` | `.` | SQLite database directory |
| `SP_DB_RESET` | `false` | Reset database on startup |
| `SP_SERVER_LISTEN` | `:4000` | Server address and port |
| `SP_BASE_URL` | `http://localhost:4000` | Public URL where SolidPing is accessible |

### URL layout

Everything SolidPing serves lives under a handful of fixed top-level paths:

| Path | What it serves |
|---|---|
| `/d` | the operator dashboard |
| `/s` | public status pages |
| `/docs` | a permanent redirect to the documentation site, docs.solidping.io |
| `/openapi`, `/openapi.yaml` | the interactive API explorer and its schema |
| `/api` | the REST API |
| `/metrics`, `/health` | Prometheus scrape endpoint and health probe |

`/` redirects to `/d/`.

:::note Older links keep working
The dashboard and the status pages used to be served at `/dash0` and
`/status0`. Both prefixes answer a permanent redirect (`301`) onto `/d` and
`/s`, preserving the rest of the path and the query string, and they will keep
doing so — there is no sunset date. Bookmarks, links in old notification
emails, and anything you pasted into a chat before the change all still land in
the right place.
:::

### Server Configuration

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_SERVER_LISTEN` | `:4000` | Listen address (e.g., `:4000`, `0.0.0.0:8080`) |
| `SP_SERVER_JOB_WORKER_NB` | `2` | Maximum concurrent background jobs (notifications, emails, aggregation). Can also be set from the dashboard (Server, Performance); the env var takes precedence. `0` disables the job runners |
| `SP_SERVER_CHECK_WORKER_NB` | `25` | Maximum concurrent checks. Idle runners cost a few KB each, so a higher value is cheap. Can also be set from the dashboard (Server, Performance); the env var takes precedence. `0` disables the check runners. See [Worker Sizing](./worker-sizing.md) |
| `SP_SCHEDULING_REVIEW_APPLY_SPREAD` | `true` | The daily scheduling review moves checks that run in the same second by a few seconds, to spread the load. `false` makes it a dry run: it logs the moves it would make and writes nothing |
| `SP_SCHEDULING_REVIEW_PEAK_RATIO` | `1.5` | A second is crowded when its check load is above this multiple of the average |
| `SP_SCHEDULING_REVIEW_MAX_MOVES_PERCENT` | `2` | At most this percentage of the checks is moved by one daily review |
| `SP_SERVER_COMPRESSION` | `true` | Gzip-compress JSON, HTML, CSS, JS, SVG and XML/Atom/YAML responses above 1 KiB. SolidPing compresses its own responses, so no reverse-proxy-side compression is needed — enabling one anyway is harmless, since a response that already carries `Content-Encoding` passes through untouched |
| `SP_SHUTDOWN_TIMEOUT` | `30s` | Graceful shutdown timeout |
| `SP_EXIT_WITH_PARENT` | `false` | Shut down when the process that started SolidPing disappears, instead of being reparented to PID 1. For servers spawned by a test harness or a wrapper script; leave off under a normal supervisor |
| `PORT` | - | Alternative to `SP_SERVER_LISTEN` (for PaaS compatibility) |
| `SP_HEADERS_CSP_EXTRA_SOURCES` | - | Extra `Content-Security-Policy` sources, as `;`-separated "directive source…" groups (see [Security Headers](/configuration/security-headers#widening-the-policy)) |

### Custom Domains & TLS

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_CUSTOM_DOMAIN_CNAME_TARGET` | host of `base_url` | Hostname customers point their status-page `CNAME` at |
| `SP_CUSTOM_DOMAIN_CNAME_MODE` | `shared` | `shared` (plain target) or `token` (per-page `<token>.cname.<target>`) |
| `SP_ACME_ENABLED` | `false` | Terminate TLS in-server with Let's Encrypt certificates obtained on demand |
| `SP_ACME_EMAIL` | - | ACME account contact — **required** when `SP_ACME_ENABLED=true` |
| `SP_ACME_CA_URL` | Let's Encrypt prod | ACME directory URL (point at LE staging while testing) |
| `SP_ACME_LISTEN_HTTP` | `:80` | HTTP-01 challenge listener; redirects everything else to HTTPS |
| `SP_ACME_LISTEN_HTTPS` | `:443` | TLS listener, feeding the normal routing |
| `SP_ACME_FALLBACK_UPSTREAM_HTTPS` | - | `host:port` of a second instance to hand unknown-SNI TLS connections to |
| `SP_ACME_FALLBACK_UPSTREAM_HTTP` | - | Same next hop for plaintext `:80` (HTTP-01 for the downstream's domains) |
| `SP_ACME_FALLBACK_UPSTREAM_PROXY_PROTOCOL` | `true` | Send a PROXY v2 header with the original client to that next hop |
| `SP_ACME_PROXY_PROTOCOL` | `false` | Read a PROXY protocol (v1/v2) preamble on both ACME listeners — needed behind a TLS passthrough, which has no `X-Forwarded-For` |
| `SP_ACME_PROXY_PROTOCOL_TRUSTED_CIDRS` | - | Comma-separated CIDRs/IPs whose PROXY header is honored; headers from anywhere else are ignored. **Required** when `SP_ACME_PROXY_PROTOCOL=true` (empty fails startup) |

Enabling `SP_ACME_ENABLED` makes the process bind two extra ports and removes
the need for a TLS-terminating reverse proxy. Leave it off to keep TLS at your
own edge. See [Custom Domains](/features/custom-domains) for the full setup.

SolidPing also compresses its own responses (`SP_SERVER_COMPRESSION`, default
`true`), so no reverse proxy in front of it needs to do so — enabling
proxy-side compression anyway is harmless, since a response that already
carries `Content-Encoding` passes through untouched.

### Distributed Workers

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_NODE_ROLE` | `all` | Node role: `all`, `api`, `jobs`, `checks`, `agent` — or a comma-separated combination of `api`, `jobs` and `checks` (`api,jobs`) |
| `SP_NODE_REGION` | - | Worker region (required when the role includes `checks`) |
| `SP_NODE_NAME` | hostname | Worker identity (`workers.slug` and `workers.name`) — overrides the OS hostname |
| `SP_REGIONS` | - | Region display definitions, as a JSON list of `{slug, emoji, name}` |
| `SP_CHECKERS_LEASE_MARGIN` | `30s` | Slack on a check job's lease, which lasts `max(period, check timeout)` plus this margin. Raise it (e.g. `2m`) on a checker region far from its database, so a slow run is not re-claimed and run twice by a peer |

Use `SP_NODE_ROLE` to run SolidPing in a distributed configuration:
- `all` - Single node running everything (default)
- `api` - Only serve the API and dashboard
- `jobs` - Only run background jobs (scheduling, cleanup)
- `checks` - Only execute health checks (worker mode)
- `agent` - Execute health checks with no database access, over an outbound connection to a SolidPing server (see [Agent Nodes](#agent-nodes))

`api`, `jobs` and `checks` can also be **combined** in one value, as a
comma-separated list:

```bash
SP_NODE_ROLE=api,jobs
```

That node serves the API/dashboard and processes background jobs, but runs no
check executor — the checks are left to separate `SP_NODE_ROLE=checks` nodes.
This is what you want when the check workers need a network setup the
public-facing node should not have: on a single-stack (IPv4-only) Kubernetes
cluster, check workers need `hostNetwork: true` to reach IPv6-only targets, and
putting the pod that serves your dashboard on the host network namespace is a
much more sensitive change than doing it for a checks-only worker. Run the main
pod as `api,jobs` and add a checks-only `hostNetwork` Deployment per region.

Rules:

- `all` and `agent` are whole-node modes and cannot be combined with anything —
  `all` already means api + jobs + checks.
- A role listed twice, an unknown role, or an empty entry (`api,`) **aborts
  startup** with a message naming the offending value. A typo never silently
  disables a subsystem.
- `SP_NODE_REGION` is required as soon as `checks` is in the list.
- Every single-value spelling keeps its exact historic behavior, so existing
  deployments need no change.
- A node whose roles serve no API (`checks`, `jobs`, `checks,jobs`) still
  answers `GET /api/mgmt/health` on `127.0.0.1` at the port of
  `SP_SERVER_LISTEN`, so `solidping healthcheck` works as a container
  healthcheck or liveness probe there too. It answers 503 when the database
  schema is gone. Nothing else is served, and nothing is exposed outside the
  host.

`SP_NODE_NAME` pins the identity a node registers under. By default the slug
is the OS hostname, lowercased and cut to 15 characters, and it must match
`^[a-z0-9][a-z0-9-]{2,20}$` (a leading digit is fine, so Docker's default
hex container-ID hostname works out of the box). Registration is an upsert on that slug, so set
`SP_NODE_NAME` whenever the hostname is not stable, not unique within its
first 15 characters, or not slug-legal:

```bash
SP_NODE_NAME=solidping-eu2
```

A node's worker that stays silent for 7 days is removed, with its internal
checks: that is what a recreated container leaves behind under its old
container ID. A node that comes back later registers again.

Two cases where it is required rather than nice to have:

- **Kubernetes with `hostNetwork: true`.** The pod shares the host UTS
  namespace, so `spec.hostname` is ignored and the container sees the node
  name — typically dotted (`eu2.example.com`), which the slug pattern
  rejects. This is the setup you need to give check workers the node's IPv6
  stack on a single-stack (IPv4-only) cluster, so an IPv6-only target can be
  checked at all.
- **Pod names that collide in the first 15 characters.** Deployment-generated
  names such as `solidping-checks-eu2-…` and `solidping-checks-us1-…` both cut
  down to `solidping-check`, and the two workers then silently share one
  `workers` row. A truncated hostname logs a WARN naming the resulting slug,
  once per process. It is only a WARN when another node can share the
  database (a role other than `all`, or an external Postgres). A single `all`
  node on SQLite logs it at DEBUG, since no other worker can take its slug.

An invalid effective slug (override or hostname-derived) aborts startup with a
message naming the offending value, rather than failing later against the
database constraint.

`SP_REGIONS` names your regions declaratively: the dashboard renders
`{emoji} {name}` wherever a region appears (check form, results, worker
load), falling back to the raw slug for undefined regions. Set it on the
main server; it seeds the `regions` system parameter at startup:

```bash
SP_REGIONS='[{"slug": "default", "emoji": "🇪🇺", "name": "EU1 (default)"}, {"slug": "us-1", "emoji": "🇺🇸", "name": "US1"}]'
```

When unset, the stored parameter (or the built-in `default` region) is
used, so edits made through the API are preserved across restarts.

A super admin can also edit the region list in the dashboard, under
**Server → Regions**. The page shows each region's status, the workers and
system agents serving it, and the checks and jobs that depend on it. It
also sets the **system default regions**: where new checks run when their
organization has no default of its own (every region when none is set). A
region that checks, jobs or live workers still use cannot be removed there.
While `SP_REGIONS` is set, changes made on that page last until the next
restart, and the page says so.

Each organization admin picks the organization's own default regions,
cloud regions and private locations alike, under **Organization →
Settings → Default regions**. Existing checks keep their regions.

### Agent Nodes

`SP_NODE_ROLE=agent` runs the same binary as an agent. An agent executes checks
like a `checks` node, but it has no database, no migrations and no HTTP server:
it opens an outbound WebSocket to a SolidPing server, claims check jobs and
sends the results back. Use it where a node cannot, or should not, reach the
database: inside a private network (a [private location](/features/private-locations)),
or in a remote region.

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_NODE_ROLE` | `all` | Set to `agent`. Implied when `SP_AGENT_ENROLLMENT_TOKEN` or `SP_AGENT_KEYS` is set and no role is given |
| `SP_AGENT_SERVER_URL` | `https://solidping.io` | Base URL of the SolidPing server the agent connects to. A cleartext `http://` URL is refused, except for `localhost`, unless `SP_AGENT_ALLOW_INSECURE_SERVER=true` |
| `SP_AGENT_ENROLLMENT_TOKEN` | - | Single-use `spe_` token, minted on the location in the dashboard. Only needed on the first run |
| `SP_AGENT_KEYS_FILE` | `/data/agent-keys.json` | Where the agent keeps the identity it generates at enrollment. Persist it (a volume), or the agent has to enroll again |
| `SP_AGENT_KEYS` | - | The same identity as a base64 value, for deployments configured by environment only (wins over the file) |
| `SP_AGENT_NAME` | hostname | Display name shown in the dashboard |

```bash
SP_NODE_ROLE=agent
SP_AGENT_SERVER_URL=https://monitoring.example.com
SP_AGENT_ENROLLMENT_TOKEN=spe_...
```

The same in `config.yml`:

```yaml
node:
  role: agent
agent:
  server_url: https://monitoring.example.com
  enrollment_token: spe_...
```

What differs from the other roles:

- `agent` cannot be combined with another role.
- The database settings (`SP_DB_*`) are not used.
- `SP_NODE_REGION` is not used: the agent serves the location its enrollment
  token was minted for.
- `SP_NODE_NAME` still pins the worker identity, see above.
- Checks may reach private addresses by default (`SP_EGRESS_ALLOW_PRIVATE`,
  see [Egress policy](/configuration/egress-policy)).

The full procedure (creating a location, enrolling, Docker and Kubernetes
examples) and every `SP_AGENT_*` variable are in
[Private locations & agents](/features/private-locations#environment-variables).

### Check Types

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_CHECKERS_ENABLED` | - | Comma-separated check type ids: an allowlist. Empty (the default) means every type. Also the `checkers.enabled` system parameter, changeable at runtime from the admin settings (the environment variable wins). A type outside the list is rejected by the API (`VALIDATION_ERROR`) unless every region of the check is a private location, whose agent reads its own host's config. Unknown ids are ignored with a startup warning. YAML key `checkers.enabled` |
| `SP_CHECKERS_DISABLED` | - | Comma-separated check type ids: a blocklist, applied after `SP_CHECKERS_ENABLED`. Same rules as above (`checkers.disabled` system parameter, runtime-changeable, env wins, API rejects them except on private locations). Existing checks of a type disabled later are kept but stop running, and cannot be edited back onto shared regions. YAML key `checkers.disabled` |
| `SP_CHECKERS_BROWSER_CDP_URL` | - | Remote headless Chrome (CDP) endpoint for [browser checks](/features/check-types#browser), e.g. `ws://browser:9222`. Required in containers — the image ships no browser |
| `SP_CHECKERS_BROWSER_CHROME_PATH` | - | Local Chrome/Chromium binary used when no CDP URL is set. Empty means "probe the usual names"; nothing is ever downloaded |
| `SP_CHECKERS_BROWSER_NO_SANDBOX` | `false` | Start the local Chrome (no CDP URL set) with `--no-sandbox`. Leave it off: the sandbox keeps a renderer exploit served by a checked page away from the SolidPing user, its database and its encryption key. Only for a container that cannot give Chrome a sandbox and where every check author is trusted. The `-chrome` image does not need it. YAML key `checkers.browser.no_sandbox`. See [Browser checks](/features/check-types#browser) |
| `SP_CHECK_ENV_ALLOWLIST` | - | Comma-separated environment variable names a check's `${env:NAME}` reference may read on this process, e.g. `SP_ACME_API_TOKEN,SP_ACME_DB_PASSWORD`. Empty (the default) means `${env:}` resolves nothing. Each private-location agent reads its own. See [Secrets: parameters and references](/cli#secrets-parameters-and-references) |
| `SP_CHECKERS_UNIX_SOCKET_PATHS` | - | Comma-separated Unix sockets this process's checks may connect to: exact socket paths, or directory prefixes ending in `/`, e.g. `/run/app/,/var/run/postgresql/`. Empty (the default) turns socket targets off. Each private-location agent reads its own. YAML key `checkers.unix_socket_paths`. Never list `/var/run/docker.sock` or `/run/`: that hands every check author root on the host. See [Unix sockets](/features/check-types#unix-sockets) |
| `SP_CHECKERS_DOCKER_SOCKET_PATHS` | `/var/run/docker.sock,/run/docker.sock` | Comma-separated Unix sockets a docker check's `unix://` host (and a container discovery endpoint) may name on this process, with the rules of `SP_CHECKERS_UNIX_SOCKET_PATHS` (exact paths, or directory prefixes ending in `/`). Set it empty to refuse every `unix://` docker host. Add `/run/user/<uid>/docker.sock` for rootless Docker, `/run/podman/podman.sock` or `/run/user/<uid>/podman/podman.sock` for Podman. Each private-location agent reads its own. YAML key `checkers.docker_socket_paths`. See [Docker](/features/check-types#docker) |
| `SP_K8S_ALLOW_IN_CLUSTER` | `false` | Let a Kubernetes cluster connection use in-cluster mode, i.e. authenticate with the service-account token mounted into SolidPing's own pod. Off by default: a member could otherwise point a connection at the server's own cluster. Self-hosted only. See [Cluster connection](/features/check-types#cluster-connection) |
| `SP_EGRESS_ALLOW_PRIVATE` | derived | Let this process's checks reach non-public addresses (loopback, RFC 1918, link-local, cloud metadata…). Unset: allowed on self-hosted and on agents, denied on SaaS shared workers. See [Egress policy](/configuration/egress-policy) |
| `HTTP_PROXY` / `HTTPS_PROXY` / `NO_PROXY` | - | Outbound HTTP proxy for HTTP, WebSocket, JavaScript, RDAP and browser checks, credentials in the URL. Ignored by checks under an enforcing egress policy. See [Outbound HTTP proxy](/configuration/outbound-proxy) |
| `SP_TOOLS_ENABLED` | `false` | Turn on the anonymous `POST /api/v1/tools/run` endpoint, which runs one `http`, `ssl`, `dns` or `tcp` check once for a visitor (the public tools of www.solidping.io). Also the `tools.enabled` system parameter. It always refuses private targets, whatever `SP_EGRESS_ALLOW_PRIVATE` says. Limits: 10 runs a minute and 100 a day per IP, 16 in flight, results cached 60 s |
| `SP_PLUGINS_DIR` | - | Directory of check plugins: one folder per plugin, each with a `manifest.json` declaring `x-` check types. Unset turns plugins off. Each private-location agent reads its own. See [Check plugins](/features/plugins) |
| `SP_TOOLS_DENIED_HOSTS` | - | Comma-separated host names the tools endpoint refuses, subdomains included, on top of the instance's own base URL host and docs host, e.g. `solidping.io` |

### Integrations

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_INTEGRATIONS_ENABLED` | - | Comma-separated integration (connection) type ids: an allowlist. Empty (the default) means every type. Also the `integrations.enabled` system parameter, runtime-changeable from the admin settings (the environment variable wins) |
| `SP_INTEGRATIONS_DISABLED` | - | Comma-separated integration type ids: a blocklist, applied after `SP_INTEGRATIONS_ENABLED`. Also the `integrations.disabled` system parameter. YAML key `integrations.disabled` |

The type ids are `slack`, `slack-webhook`, `discord`, `webhook`, `email`, `googlechat`, `mattermost`,
`msteams`, `msteams-bot`, `telegram-bot`, `ntfy`, `gotify`, `waha`, `matrix`, `zulip`, `pagerduty`, `a2a`,
`pushover`, `twilio`, `smsfactor`, `freebox`, `webpush`, `kubernetes`, `otlp-logs` and `syslog`. Creating, updating or testing a connection
of a forbidden type returns `VALIDATION_ERROR`; existing connections stay listed (marked
`disabledReason: "server"`, shown as "Disabled on this server" in the dashboard) and can be deleted, but
they stop sending: their notification jobs end with a permanent error and a log line, with no retry.
Existing connections of a forbidden type stop sending, and the `freebox` and `kubernetes` data-source connections stop
being used by their checks.
The dashboard reads the resolved list from `GET /api/v1/config` (`integrations.disabledTypes`).

```yaml
integrations:
  disabled: [telegram-bot]
```

### Logging

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_LOG_LEVEL` | `info` | Log level: `debug`, `info`, `warn`, `error` |
| `LOG_LEVEL` | - | Fallback for `SP_LOG_LEVEL`, used when `SP_LOG_LEVEL` is not set |
| `SP_LOG_FORMAT` | `auto` | Output format: `auto`, `text` (key=value logfmt), `json` (one object per record, for log collectors), `pretty` (colourized, for people) |
| `NO_COLOR` | - | Set to any value to disable coloured output ([no-color.org](https://no-color.org/)) |
| `FORCE_COLOR` | - | Set to any value to force coloured output when neither a terminal nor a container is detected |

`auto` picks the format when the server starts:

- `json` on Kubernetes (`KUBERNETES_SERVICE_HOST` is set). The Helm chart also sets `SP_LOG_FORMAT=json` explicitly.
- `pretty` when the output is a terminal, or inside a Docker or Podman container (`/.dockerenv` or `/run/.containerenv` exists), so `docker logs` is readable.
- `text` otherwise.

If you ship Docker logs to a log collector, set `SP_LOG_FORMAT=json`.

`pretty` is coloured on a terminal and in a container. A typo in `SP_LOG_FORMAT` falls back to `auto`.

### Authentication

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_AUTH_JWT_SECRET` | auto-generated | JWT signing secret; leave it empty to have one generated and stored in the database — see [JWT Configuration](/configuration/authentication#jwt-configuration) |
| `SP_AUTH_REGISTRATION_EMAIL_PATTERN` | - | Restrict registration by email regex |
| `SP_AUTH_REGISTRATION_MAX_PENDING_PER_IP` | `0` (`10` in SaaS mode) | Unconfirmed sign-ups allowed per client IP over 24 hours, plus at most one sign-up per minute; `0` for no limit — see [Limiting Unconfirmed Sign-Ups per IP](/configuration/authentication#limiting-unconfirmed-sign-ups-per-ip) |
| `SP_AUTH_AUTO_PERSONAL_ORG` | `true` in SaaS mode, else `false` | Create a personal organization for a user who signs in belonging to none — see [Sign-up and organizations](/configuration/authentication#sign-up-and-organizations) |
| `SP_AUTH_PASSWORD_ALGORITHM` | `argon2id` | Password hashing algorithm (`argon2id` or `bcrypt`) — see [Password Hashing](/configuration/authentication#password-hashing) for cost parameters |

### OAuth Providers

Set both `_CLIENT_ID` and `_CLIENT_SECRET` to enable each provider:

| Provider | Variables |
|----------|-----------|
| Google | `SP_GOOGLE_CLIENT_ID`, `SP_GOOGLE_CLIENT_SECRET` |
| GitHub | `SP_GITHUB_CLIENT_ID`, `SP_GITHUB_CLIENT_SECRET` |
| GitLab | `SP_GITLAB_CLIENT_ID`, `SP_GITLAB_CLIENT_SECRET` |
| Microsoft | `SP_MICROSOFT_CLIENT_ID`, `SP_MICROSOFT_CLIENT_SECRET`, `SP_MICROSOFT_TENANT_ID` (default `common`) |
| Slack | `SP_SLACK_CLIENT_ID`, `SP_SLACK_CLIENT_SECRET` |
| Discord | `SP_DISCORD_ENABLED`, `SP_DISCORD_CLIENT_ID`, `SP_DISCORD_CLIENT_SECRET` |

Users can also enable TOTP two-factor authentication on their accounts. See [Authentication](/configuration/authentication) for details.

### Run Mode

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_RUN_MODE` | - | Runtime mode: `test` (seed test data), `demo` |
| `SP_SAMPLE_CHECKS` | `true` | `false` starts a fresh install with an empty default organization, without the sample checks. They contact `google.com`, `github.com`, `solidping.io` (ping, website and port 443) and the DNS record of `cloudflare.com`, never a public DNS resolver. A sample this server cannot run (the ping without an ICMP socket) is not created, and the log says how to fix it. Read on the first boot only: changing it later neither removes nor adds checks. The `test` and `demo` run modes always seed their data. See [Sample checks](../features/sample-checks.md). |
| `SP_CHECK_TEMPLATE_SHARING` | `true` | `false` turns check template sharing off for the whole instance (config key `checks.template_sharing`): the public template routes answer 404 and no template can be set to `link` or `listed`. See [Share a template](../features/check-templates.md#share-a-template). |

### Public Live Demo

An optional shared, read-only demo organization anyone can sign into from the
login page — a real account on a real instance, not a mock. It is **off by
default**, so a self-hosted install is unaffected until you switch it on.

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_DEMO_ENABLED` | `false` | Create the demo organization, user and check catalogue, and advertise them on `/api/v1/config` |
| `SP_DEMO_ORG_SLUG` | `demo` | The demo organization's slug |
| `SP_DEMO_EMAIL` | `demo@solidping.io` | The demo account's address |
| `SP_DEMO_PASSWORD` | `demo` | The demo account's password — **public by design**, served on `/api/v1/config` and shown on the login page. Never reuse a real one |
| `SP_DEMO_CHECK_TTL` | `1h` | How long a check a visitor creates survives before it is cleaned up |
| `SP_DEMO_CLEANUP_INTERVAL` | `30m` | How often the cleanup job runs |

A demo session may create a check and edit or delete **its own**; every other
write is refused with `403 DEMO_READ_ONLY`, and the seeded catalogue is
untouchable.

The same rules apply over [MCP](/features/mcp). A demo session can
connect an agent, complete the handshake, list tools and call every read tool.
Of the mutating tools it may call `create_check`, `update_check` and
`delete_check`, on its own checks only. Every other mutating tool answers a
JSON-RPC error with code `-32002`, the same message as the REST refusal, and
`data.code` set to `DEMO_READ_ONLY`.

#### Deep-linking into the demo

| Link | |
|---|---|
| `https://solidping.io/demo` | **the canonical one** — use this in marketing copy, docs and emails. A one-word shortcut that only exists while `demo.enabled` is on |
| `https://solidping.io/d/login?demo=true` | the address the shortcut redirects to |
| `https://solidping.io/d/?demo=true` | the dashboard root |
| `https://solidping.io/d/orgs/<any-org>/login?demo=true` | any organization's login page |
| `https://solidping.io/d/orgs/<any-org>?demo=true` | any organization's dashboard |

Append `?demo=true` (or `?demo=1`) to any of the last four and the visitor is
signed into the demo on load, with no login form and no clicks. The
organization named in the path is irrelevant: the flag always signs into the
configured demo organization. It also **outranks a session the visitor
already holds** — following the link from your own organization puts you in the
demo, and following it while already in the demo simply takes you there without
signing in again. Replace `solidping.io` with your own host on a self-hosted
install.

### Encryption

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_ENCRYPTION_MASTER_KEY` | - | Base64-encoded 32-byte key for credential encryption at rest |
| `SP_ENCRYPTION_MASTER_KEY_FILE` | - | Path to a file holding the base64 master key |
| `SP_ENCRYPTION_AUTO_MIGRATE` | `true` | Encrypt existing plaintext credentials on startup |
| `SP_ENCRYPTION_GENERATE_KEY` | `false` | Generate `SP_ENCRYPTION_MASTER_KEY_FILE` on first start when it does not exist. The official container images set it to `true` with `SP_ENCRYPTION_MASTER_KEY_FILE=/data/encryption.key` |

See [Security & Encryption](/configuration/security) for the full guide — credential encryption, and why refresh tokens, API tokens and single-use links are stored only as hashes.

### File Storage

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_FILESTORAGE_TYPE` | `local` | Backend: `local` or `s3` |
| `SP_FILESTORAGE_LOCAL_ROOT` | `./data/files` | Local backend root — must be a mounted volume in a container, or uploads are lost on the next restart |
| `SP_FILESTORAGE_S3_BUCKET` | - | S3 bucket name (required when `SP_FILESTORAGE_TYPE=s3`) |
| `SP_FILESTORAGE_S3_REGION` | - | S3 region — required by the SDK even for stores that ignore it |
| `SP_FILESTORAGE_S3_ENDPOINT` | - | Custom endpoint for S3-compatible stores (MinIO, OVHcloud, …). Empty = AWS S3 |

See [File Storage](/configuration/file-storage) for the full backend guide,
S3 credential resolution, and worked examples.

`SP_ARCHIVE_ENABLED=true` also archives the results that aggregation deletes
into this storage, as Vortex files: see [Result Archive](/configuration/result-archive).

### Product Analytics

Analytics is **off by default** — with no project API key set, the server sends
nothing and the dashboard loads no analytics code whatsoever.

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_POSTHOG_PROJECT_API_KEY` | - | Public `phc_…` PostHog browser key. Empty = analytics entirely off |
| `SP_POSTHOG_HOST` | – (first-party proxy) | PostHog ingestion endpoint. Empty: the dashboard captures through the built-in first-party proxy, which forwards to `https://eu.i.posthog.com` |
| `SP_POSTHOG_PERSONAL_API_KEY` | - | Optional server-side key (stored as a secret, never sent to the browser) |
| `SP_POSTHOG_ENABLED` | `true` | Kill switch — never enables anything on its own |
| `SP_POSTHOG_REQUIRE_CONSENT` | `true` | Ask each dashboard visitor before loading PostHog. `false` skips the consent banner (DNT/GPC and profile opt-out still honored) |

See [Product Analytics](/configuration/analytics) for exactly what is and is not sent.

### Anonymous Usage Ping

Release builds send one anonymous usage ping a day. It is **on by default**.

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_I_USE_BUT_DONT_WANT_TO_HELP` | - | `true` turns the ping off. A value that is not a boolean also turns it off |
| `SP_USAGE_URL` | `https://usage.solidping.io/v1/solidping/pings` | Where the ping is sent |

See [Usage Ping](/configuration/usage-ping) for exactly what is and is not sent.

### GitHub star nudges

SolidPing discreetly invites users to star the GitHub repository: a link in the dashboard
sidebar, a one-time prompt on the dashboard home, one startup log line and one CLI line after
`sp auth login`. Nothing is rewarded.

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_APP_STARPROMPT` | `true` | Set to `false` to hide the sidebar link and the prompt and silence the log and CLI lines |
| `SP_APP_ACQUISITIONPROMPT` | `true` | Asks once, after the first check, how the user heard about SolidPing. Every user is asked in SaaS mode, organization admins only on a self-hosted instance. The answer, an optional free text and the user's email are sent from the browser to `https://contact.solidping.io`, never the address of the instance. Set to `false` to never ask |

### Observability

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_PROMETHEUS_ENABLED` | `true` | Master switch for the Prometheus `/metrics` endpoint |
| `SP_PROMETHEUS_PATH` | `/metrics` | Metrics endpoint path |
| `SP_METRICS_SCRAPE_TOKEN` | - | Bearer token required to scrape `/metrics`; unset means 404 (see [Observability](/features/observability#prometheus-metrics)) |
| `SP_SENTRY_DSN` | - | Sentry DSN for error tracking |
| `SP_OTEL_ENABLED` | `false` | Enable OpenTelemetry export |
| `SP_OTEL_ENDPOINT` | - | OTLP collector endpoint |
| `SP_OTEL_AUDIT_ENABLED` | `false` | Since v0.70. Send every organization's audit events as OTLP log records; needs `SP_OTEL_ENABLED` |
| `SP_OTEL_AUDIT_CATEGORIES` | the default set | Since v0.70. Comma-separated audit categories of that stream |

See [Observability](/features/observability) for Sentry and OpenTelemetry details.

### Server-wide audit streams

*Since v0.70.* Every organization's audit events to one collector of the operator.
Details, guarantees and the privacy note: [Audit log](/features/audit-log#for-the-whole-server-self-hosted).

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_AUDIT_SYSLOG_HOST` | - | Syslog receiver. Setting it turns the server-wide syslog stream on |
| `SP_AUDIT_SYSLOG_PORT` | 6514 with TLS, 514 without | Receiver port |
| `SP_AUDIT_SYSLOG_TRANSPORT` | tls | `tls` or `tcp` |
| `SP_AUDIT_SYSLOG_CA_FILE` | system roots | PEM file of the CA certificates |
| `SP_AUDIT_SYSLOG_CLIENT_CERT_FILE` | - | PEM client certificate, for mutual TLS |
| `SP_AUDIT_SYSLOG_CLIENT_KEY_FILE` | - | PEM client key, for mutual TLS |
| `SP_AUDIT_SYSLOG_SERVER_NAME` | the host | Name verified in the receiver's certificate |
| `SP_AUDIT_SYSLOG_FRAMING` | octet-counting | or `newline` |
| `SP_AUDIT_SYSLOG_FACILITY` | logaudit | Facility name or number (0 to 23) |
| `SP_AUDIT_SYSLOG_APP_NAME` | solidping | RFC 5424 APP-NAME |
| `SP_AUDIT_SYSLOG_HOSTNAME` | host of the base URL | RFC 5424 HOSTNAME |
| `SP_AUDIT_SYSLOG_CATEGORIES` | the default set | Comma-separated audit categories |

### Runtime memory

Go runtime memory guardrails. A native `GOMEMLIMIT` or `GOGC` environment
variable always wins over these.

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_RUNTIME_MEMORY_LIMIT` | - | Soft cap on the Go heap (`GOMEMLIMIT`), e.g. `128MiB`, `1GiB` or bytes. The runtime collects more often near it, it never refuses memory |
| `SP_RUNTIME_AUTO_MEMORY_LIMIT` | `true` | When no cap is set: derive one from the container's cgroup memory limit × the ratio below. With no cgroup limit, a Linux host with at most 2 GiB of RAM gets half of it |
| `SP_RUNTIME_MEMORY_LIMIT_RATIO` | `0.9` | Fraction of the cgroup limit used as the soft cap |
| `SP_RUNTIME_GC_PERCENT` | - | Heap growth target (`GOGC`). Lower trims memory for more GC work. Empty leaves Go's default (100) |

The startup log line `Runtime memory guardrails applied` shows the effective
values and where they came from. For small hosts see
[Small hosts](/installation/linux#small-hosts-1-gb-and-less).

### AI-authored checks

| Variable | Default | Description |
|----------|---------|-------------|
| `SP_AI_PROVIDER` | - | `openai` (Chat Completions, also every OpenAI-compatible endpoint) or `anthropic` (Messages API). Empty turns the feature off |
| `SP_AI_BASE_URL` | driver default | Endpoint base URL, e.g. `https://ark.ap-southeast.bytepluses.com/api/v3` for BytePlus ModelArk |
| `SP_AI_API_KEY` | - | Provider key. Never logged, never sent to workers or agents |
| `SP_AI_MODEL` | - | Model ID, passed verbatim. Required when `SP_AI_PROVIDER` is set |
| `SP_AI_MAX_TURNS` | `12` | Cap of the agent loop (LLM calls per generation or repair) |
| `SP_AI_TIMEOUT` | `120s` | Timeout of one LLM call |

See [AI-authored checks](/features/ai-authored-checks).

### Development

| Variable | Description |
|----------|-------------|
| `SP_REDIRECTS` | Dev proxy redirects (format: `/path:host:port/target,...`) |

## Example Configuration

### Environment Variables

```bash
# Database (PostgreSQL)
SP_DB_TYPE=postgres
SP_DB_URL=postgresql://solidping:password@localhost:5432/solidping?sslmode=disable

# Server
SP_BASE_URL=https://monitoring.example.com
SP_SERVER_LISTEN=:4000

# Workers
SP_SERVER_JOB_WORKER_NB=4
SP_SERVER_CHECK_WORKER_NB=8

# Authentication (leave SP_AUTH_JWT_SECRET unset to auto-generate a secret)
SP_AUTH_JWT_SECRET=$(openssl rand -base64 48)
SP_GOOGLE_CLIENT_ID=your-google-client-id
SP_GOOGLE_CLIENT_SECRET=your-google-client-secret

# Logging
SP_LOG_LEVEL=info
SP_LOG_FORMAT=auto
```

### Configuration File (config.yml)

```yaml
db:
  type: postgres
  url: postgresql://solidping:password@localhost:5432/solidping?sslmode=disable

base_url: https://monitoring.example.com

server:
  listen: ":4000"
  job_worker:
    nb: 4
  check_worker:
    nb: 8
  shutdown_timeout: 30s

auth:
  # Leave jwt_secret unset to auto-generate a secret, or set it to the output
  # of `openssl rand -base64 48` (at least 32 bytes).
  # jwt_secret: <output of openssl rand -base64 48>

email:
  enabled: true
  host: smtp.example.com
  port: 587
  username: noreply@example.com
  password: smtp-password
  from: noreply@example.com
  from_name: SolidPing

slack:
  app_id: your-slack-app-id
  client_id: your-slack-client-id
  client_secret: your-slack-client-secret
  signing_secret: your-slack-signing-secret
```

## CLI Configuration

The SolidPing CLI client (`sp`) uses its own configuration:

| Variable | Default | Description |
|----------|---------|-------------|
| `SOLIDPING_CONFIG` | `~/.config/solidping/settings.json` | CLI config file path |
| `SOLIDPING_URL` | - | Server URL override |
| `SOLIDPING_ORG` | - | Organization override |
| `SOLIDPING_VERBOSE` | `false` | Verbose CLI logging |

## Sections

- [Database Configuration](/configuration/database) - PostgreSQL and SQLite options
- [Notifications](/configuration/notifications) - Email, Slack, Discord, webhooks, and more
- [Authentication](/configuration/authentication) - OAuth providers, 2FA, and access control
- [Security & Encryption](/configuration/security) - Credential encryption at rest, and tokens stored hashed so a database dump replays nothing
- [Security Headers](/configuration/security-headers) - Content-Security-Policy, framing and embedding status pages
- [File Storage](/configuration/file-storage) - Where uploaded blobs (org logos, status-page assets, screenshots) are stored, and the container volume trap
- [Result Archive](/configuration/result-archive) - Optionally keep the results that aggregation deletes, as Vortex files in the file storage
- [Product Analytics](/configuration/analytics) - Optional PostHog integration, off unless configured
- [Data Retention](/configuration/data-retention) - How long raw results and summaries are kept, and how to tune it

## Security Recommendations

:::warning Production Security
Always change these in production:
- Never copy an example `SP_AUTH_JWT_SECRET` from these docs: leave it empty so SolidPing generates one, or set a random value of at least 32 bytes (see [JWT Configuration](/configuration/authentication#jwt-configuration))
- Database passwords - Use strong, unique passwords
- Set `SP_BASE_URL` to your public URL
- Email credentials - Store securely, never commit to version control
:::
