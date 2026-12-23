---
sidebar_position: 2
title: Docker Compose
---

# Docker Compose Installation

Docker Compose is ideal for local development or small production deployments where you want to run SolidPing with its database in a single configuration.

## Development Setup

This setup includes hot-reload for development:

```yaml
version: '3.8'

services:
  postgres:
    image: postgres:16-alpine
    ports:
      - "55432:5432"
    environment:
      POSTGRES_USER: postgres
      POSTGRES_PASSWORD: postgres
      POSTGRES_DB: postgres
    volumes:
      - postgres-data:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U postgres"]
      interval: 5s
      timeout: 5s
      retries: 5

  solidping:
    image: ghcr.io/fclairamb/solidping:latest
    ports:
      - "4000:4000"
    environment:
      SP_DB_TYPE: postgres
      SP_DB_URL: postgresql://postgres:postgres@postgres:5432/postgres?sslmode=disable
      SP_LOG_LEVEL: debug
      # Password of the first login as admin@solidping.io.
      SP_ADMIN_PASSWORD: solidpass
    volumes:
      - solidping-data:/data
    depends_on:
      postgres:
        condition: service_healthy

volumes:
  postgres-data:
  solidping-data:
```

:::warning Don't skip the `solidping-data` volume
SolidPing also stores a handful of blobs (org logos, status-page assets,
incident screenshots) outside the database, at `SP_FILESTORAGE_LOCAL_ROOT`
(default `/data/files` in the image). Without a mounted volume there, every
upload is destroyed the next time the container is recreated — silently. See
[File Storage](/configuration/file-storage) for the S3 alternative, which has
no such constraint and is the only option once you run more than one
`solidping` replica.
:::

## Production Setup

The repository's root
[`docker-compose.yml`](https://github.com/solidping/solidping/blob/main/docker-compose.yml)
is a ready-to-run production file (released image, PostgreSQL, persistent
volumes, no default credential). From a clone:

```bash
echo "POSTGRES_PASSWORD=$(openssl rand -hex 24)" > .env
echo "SP_ADMIN_PASSWORD=solidpass" >> .env
docker compose up -d
```

Then open [http://localhost:4000](http://localhost:4000) and sign in as
`admin@solidping.io` with the `SP_ADMIN_PASSWORD` value. The first login asks
for a new password. Without `SP_ADMIN_PASSWORD` in `.env`, the password is
generated and printed once: `docker compose logs solidping | grep "First login"`.

Password already changed, then lost? Since v0.78, run `docker compose exec solidping /app/solidping admin reset-password`: see
[Resetting a password from the command line](/configuration/authentication#resetting-a-password-from-the-command-line).

`docker compose up` refuses to start until `.env` sets the password. Every
secret SolidPing stores (check credentials, integration tokens, the JWT signing
key) is encrypted with a master key that never enters the database. On first
start the server generates it in the `solidping-data` volume
(`/data/encryption.key`, `SP_ENCRYPTION_GENERATE_KEY`). Back that volume up
separately from the database: losing the key loses those secrets. To manage the
key yourself instead, add `SP_ENCRYPTION_MASTER_KEY=$(openssl rand -base64 32)`
to `.env`: it wins over the generated file. See
[Security](/configuration/security).

An install made from this file before it set up the key needs nothing: after
the upgrade the server generates the key, and `SP_ENCRYPTION_AUTO_MIGRATE` (on
by default) encrypts the secrets stored in plaintext until then, the JWT
signing key included. Signed-in users stay signed in.

To write your own, use stronger credentials and persistent storage:

```yaml
version: '3.8'

services:
  postgres:
    image: postgres:16-alpine
    restart: unless-stopped
    environment:
      POSTGRES_USER: solidping
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD}
      POSTGRES_DB: solidping
    volumes:
      - postgres-data:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U solidping"]
      interval: 10s
      timeout: 5s
      retries: 5

  solidping:
    image: ghcr.io/fclairamb/solidping:latest
    restart: unless-stopped
    ports:
      - "4000:4000"
    environment:
      SP_DB_TYPE: postgres
      SP_DB_URL: postgresql://solidping:${POSTGRES_PASSWORD}@postgres:5432/solidping?sslmode=disable
      SP_ENCRYPTION_MASTER_KEY_FILE: /data/encryption.key
      SP_ENCRYPTION_GENERATE_KEY: "true"
      SP_ADMIN_PASSWORD: ${SP_ADMIN_PASSWORD:-}
      SP_EMAIL_ENABLED: "true"
      SP_EMAIL_HOST: ${SMTP_HOST}
      SP_EMAIL_PORT: "587"
      SP_EMAIL_USERNAME: ${SMTP_USERNAME}
      SP_EMAIL_PASSWORD: ${SMTP_PASSWORD}
      SP_EMAIL_FROM: ${SMTP_FROM}
      SP_LOG_LEVEL: info
    volumes:
      - solidping-data:/data
    depends_on:
      postgres:
        condition: service_healthy

volumes:
  postgres-data:
  solidping-data:
```

Create a `.env` file with your secrets:

```bash
POSTGRES_PASSWORD=your-secure-database-password
SMTP_HOST=smtp.example.com
SMTP_USERNAME=your-smtp-username
SMTP_PASSWORD=your-smtp-password
SMTP_FROM=noreply@example.com
```

## Running

```bash
# Start in background
docker-compose up -d

# View logs (coloured "pretty" format by default in a container)
docker-compose logs -f solidping

# Stop
docker-compose down

# Stop and remove volumes (WARNING: deletes data)
docker-compose down -v
```

If you ship the container logs to a log collector, set `SP_LOG_FORMAT: json`. See [Logging](/configuration#logging).

## With Reverse Proxy (Traefik)

Example with Traefik for automatic HTTPS:

```yaml
version: '3.8'

services:
  traefik:
    image: traefik:v2.10
    command:
      - "--api.insecure=true"
      - "--providers.docker=true"
      - "--entrypoints.web.address=:80"
      - "--entrypoints.websecure.address=:443"
      - "--certificatesresolvers.letsencrypt.acme.httpchallenge=true"
      - "--certificatesresolvers.letsencrypt.acme.httpchallenge.entrypoint=web"
      - "--certificatesresolvers.letsencrypt.acme.email=admin@example.com"
      - "--certificatesresolvers.letsencrypt.acme.storage=/letsencrypt/acme.json"
    ports:
      - "80:80"
      - "443:443"
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock:ro
      - letsencrypt:/letsencrypt

  postgres:
    image: postgres:16-alpine
    restart: unless-stopped
    environment:
      POSTGRES_USER: solidping
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD}
      POSTGRES_DB: solidping
    volumes:
      - postgres-data:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U solidping"]
      interval: 10s
      timeout: 5s
      retries: 5

  solidping:
    image: ghcr.io/fclairamb/solidping:latest
    restart: unless-stopped
    environment:
      SP_DB_TYPE: postgres
      SP_DB_URL: postgresql://solidping:${POSTGRES_PASSWORD}@postgres:5432/solidping?sslmode=disable
      SP_ENCRYPTION_MASTER_KEY_FILE: /data/encryption.key
      SP_ENCRYPTION_GENERATE_KEY: "true"
      SP_ADMIN_PASSWORD: ${SP_ADMIN_PASSWORD:-}
    volumes:
      - solidping-data:/data
    labels:
      - "traefik.enable=true"
      - "traefik.http.routers.solidping.rule=Host(`monitoring.example.com`)"
      - "traefik.http.routers.solidping.entrypoints=websecure"
      - "traefik.http.routers.solidping.tls.certresolver=letsencrypt"
      - "traefik.http.services.solidping.loadbalancer.server.port=4000"
    depends_on:
      postgres:
        condition: service_healthy

volumes:
  postgres-data:
  solidping-data:
  letsencrypt:
```

## Browser checks (headless Chrome) {#browser-checks-headless-chrome}

The SolidPing image is distroless and ships no browser. The production
`docker-compose.yml` already carries a pinned headless Chrome `browser` service,
and `SP_CHECKERS_BROWSER_CDP_URL: ws://browser:9222` is set on `solidping`. It is
off by default (a compose profile); one flag turns it on:

```bash
docker compose --profile browser up -d
```

Until then the dashboard warns that the server has no headless Chrome. SolidPing
re-probes within a minute, so starting the profile later needs no restart. To
run without a second container, use the
[`-chrome` image](./docker.md#browser-checks) instead.

Notes:

- **Pin the tag.** Every worker should run the same Chrome version, so a page
  that renders in one region renders in all of them.
- **Do not publish port 9222.** A reachable CDP endpoint is remote control of a
  browser; keep it on the compose network only.
- **Under an enforcing [egress policy](/configuration/egress-policy#browser-checks)**,
  a separate `browser` service cannot reach SolidPing's egress proxy, so a page
  can still send requests to private addresses (their content never reaches the
  result). To block them at the connection, run the browser in SolidPing's
  network namespace (`network_mode: "service:solidping"` on `browser`) and set
  `SP_CHECKERS_BROWSER_CDP_URL: ws://127.0.0.1:9222`.
- **Behind an outbound HTTP proxy**, set `HTTP_PROXY` / `HTTPS_PROXY` (with
  credentials in the URL) and `NO_PROXY` on `solidping`, not on `browser`:
  SolidPing hands the proxy to Chrome and answers its authentication. The
  proxy must be reachable from the `browser` container. See
  [Outbound HTTP proxy](/configuration/outbound-proxy#browser-checks).
- The repository's development `docker-compose.dev.yml` carries this service behind a
  profile — `docker compose -f docker-compose.dev.yml --profile browser up -d`.
- Without `SP_CHECKERS_BROWSER_CDP_URL`, SolidPing falls back to a locally
  installed Chrome (`SP_CHECKERS_BROWSER_CHROME_PATH`, or the usual binary
  names). It never downloads one.

## Next Steps

- [Configuration Guide](/configuration) - All configuration options
- [File Storage](/configuration/file-storage) - Local volume vs. S3 for uploaded blobs
- [Kubernetes Deployment](/installation/kubernetes) - For larger deployments
