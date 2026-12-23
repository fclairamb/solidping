---
sidebar_position: 1
title: Docker
---

# Docker Installation

Docker is the recommended way to run SolidPing. It provides isolation, easy updates, and consistent behavior across environments.

## Quick Start

### With SQLite (Simplest)

For testing or small deployments, you can use SQLite as the database. The
image already defaults to it, storing the database file and uploaded blobs
under `/data`, so a single mounted volume is enough:

```bash
docker run -d \
  --pull always \
  --name solidping \
  --hostname solidping \
  -p 4000:4000 \
  -v solidping-data:/data \
  -e SP_ADMIN_PASSWORD='solidpass' \
  ghcr.io/fclairamb/solidping:latest
```

`SP_ADMIN_PASSWORD` is the password of the first login (see
[Accessing the Dashboard](#accessing-the-dashboard)). Leave it out and one is
generated and printed in the logs instead.

`--pull always` makes Docker check the registry for a newer image. Without it,
`docker run` reuses any `latest` image already on the machine, which can be
several releases old.

`--hostname` keeps the worker's name the same when the container is recreated
(on each upgrade). Without it, the name is the container ID: each recreate
registers a new worker, and the old one is removed after 7 days without
activity. `SP_NODE_NAME` does the same
([configuration](../configuration/index.md)).

### With PostgreSQL (Recommended for Production)

For production deployments, PostgreSQL is recommended. Uploaded blobs still
default to `/data/files`, so keep mounting `/data`:

```bash
docker run -d \
  --pull always \
  --name solidping \
  --hostname solidping \
  -p 4000:4000 \
  -v solidping-data:/data \
  -e SP_DB_TYPE=postgres \
  -e SP_DB_URL="postgresql://user:password@host:5432/solidping" \
  -e SP_ADMIN_PASSWORD='solidpass' \
  ghcr.io/fclairamb/solidping:latest
```

#### PostgreSQL over its Unix socket

When PostgreSQL runs on the Docker host, mount its socket directory and leave
the URL host empty: the socket **directory** goes in the `host` parameter.

```bash
docker run -d \
  --pull always \
  --name solidping \
  --hostname solidping \
  -p 4000:4000 \
  -v solidping-data:/data \
  -v /var/run/postgresql:/var/run/postgresql \
  -e SP_DB_TYPE=postgres \
  -e SP_DB_URL="postgresql://user:password@/solidping?host=/var/run/postgresql&sslmode=disable" \
  ghcr.io/fclairamb/solidping:latest
```

A non-default port needs `&port=5433` (it names the socket file,
`.s.PGSQL.5433`). A percent-encoded host (`@%2Fvar%2Frun%2Fpostgresql/`) does
not work: Go's URL parser rejects it before the driver sees it, so use the
`host` parameter, which also wins over a host in the URL (`@localhost:5432/`). More in [Database configuration](../configuration/database.md#unix-domain-socket).

Every value can be overridden with `-e` — Postgres above is the usual reason,
but the same applies to `SP_FILESTORAGE_LOCAL_ROOT` if you want uploads on a
different path.

:::warning Don't skip the volume
SolidPing stores the SQLite database (unless you switch to Postgres) and a
handful of blobs (org logos, status-page assets, incident screenshots)
under `/data` by default. Without a mounted volume there, everything is
destroyed on the next `docker stop` / `docker run` cycle — silently. See
[File Storage](/configuration/file-storage) for the S3 alternative, which has
no such constraint.
:::

### Data directory permissions

The image runs as the distroless `nonroot` user (uid/gid `65532`). Bind mounts
(`-v /srv/solidping:/data`) keep the host directory's ownership, and Docker
creates a missing host directory as `root:root`, which that user cannot write.
SolidPing then refuses to start with `data directory not writable`. Older
versions reported `unable to open database file (14)` instead.

This applies with PostgreSQL too: `/data/files` still holds uploads and the
[agent image cache](../configuration/file-storage.md#what-it-holds). There the
server starts anyway, and logs `agent image cache disabled: the file storage
directory is not writable` (older versions: `could not cache an agent image
layer ... permission denied`).

Fix it in one of three ways:

- Give the directory to the container's user: `sudo chown -R 65532:65532 /srv/solidping`.
- Run the container as a user that owns the directory: `docker run --user "$(id -u):$(id -g)" ...`.
- Use a named volume (`-v solidping-data:/data`, as above). Docker seeds it
  from the image with the right ownership.

## Environment Variables

| Variable | Image default | Bare-binary default | Description |
|----------|---------|---------|-------------|
| `SP_ADMIN_PASSWORD` | - | - | First password of `admin@solidping.io`, asked to change at the first login. Unset: generated and printed once in the logs |
| `SP_DB_TYPE` | `sqlite` | `sqlite` | Database type: `postgres`, `sqlite`, `sqlite-memory` |
| `SP_DB_URL` | - | - | PostgreSQL connection string (required if `SP_DB_TYPE=postgres`) |
| `SP_DB_DIR` | `/data` | `.` | Directory for SQLite database file |
| `SP_SERVER_LISTEN` | `:4000` | `:4000` | Server listen address and port |
| `SP_FILESTORAGE_LOCAL_ROOT` | `/data/files` | `./data/files` | Where uploaded blobs (org logos, status-page assets, screenshots) are written — must be a mounted volume, see [File Storage](/configuration/file-storage) |

The "bare-binary default" column applies only when running `solidping`
directly, outside Docker — the published image sets the first three via
`ENV` so a bare `docker run -v solidping-data:/data` just works.

On a small host (1 GB of RAM or less), see
[Small hosts](/installation/linux#small-hosts-1-gb-and-less) for the
memory settings. Note that `docker stats` also counts the page cache of the
image the container read, so read `RssAnon` instead.

## Docker Compose Example

Create a `docker-compose.yml` file:

```yaml
version: '3.8'

services:
  postgres:
    image: postgres:16-alpine
    environment:
      POSTGRES_USER: solidping
      POSTGRES_PASSWORD: solidping
      POSTGRES_DB: solidping
    volumes:
      - postgres-data:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U solidping"]
      interval: 5s
      timeout: 5s
      retries: 5

  solidping:
    image: ghcr.io/fclairamb/solidping:latest
    ports:
      - "4000:4000"
    environment:
      SP_DB_TYPE: postgres
      SP_DB_URL: postgresql://solidping:solidping@postgres:5432/solidping?sslmode=disable
      SP_ADMIN_PASSWORD: ${SP_ADMIN_PASSWORD:-}
    volumes:
      - solidping-data:/data
    depends_on:
      postgres:
        condition: service_healthy

volumes:
  postgres-data:
  solidping-data:
```

Choose the first admin password in a `.env` file next to it, then start the
services:

```bash
echo "SP_ADMIN_PASSWORD=solidpass" > .env
docker compose up -d
```

## Accessing the Dashboard

Once running, access the dashboard at [http://localhost:4000](http://localhost:4000).

**First login:**
- Email: `admin@solidping.io`
- Password: the value of `SP_ADMIN_PASSWORD`

`SP_ADMIN_PASSWORD` is read when the account is created, on the first start.
Without it, SolidPing generates a password and prints it once in the logs:
`docker logs <container> 2>&1 | grep "First login"` (Compose:
`docker compose logs solidping | grep "First login"`). Lost it? Restart with
`SP_ADMIN_PASSWORD` set: see
[Password of the first admin](/configuration/authentication#password-of-the-first-admin).

Password already changed, then lost? Since v0.78, run `docker exec <container> /app/solidping admin reset-password`: see
[Resetting a password from the command line](/configuration/authentication#resetting-a-password-from-the-command-line).

:::warning First login sets a new password
The first password buys you exactly one login. SolidPing lands you on a "set a new password" screen and the account
can do nothing else until you complete it — over the API, every endpoint except
`POST /api/v1/auth/change-password`, `GET /api/v1/auth/me` and
`POST /api/v1/auth/logout` answers `403` with code `PASSWORD_CHANGE_REQUIRED`.

This applies to any fresh database, self-hosted or not. There is no setting
that turns it off.
:::

The same screen asks for your own email address while the account still uses
`admin@solidping.io`. It is optional there, and you can change it later from
**Account > Profile**. To start with your own address instead, set
`SP_ADMIN_EMAIL` before the first start (see [Changing an email address](/configuration/authentication#changing-an-email-address)).

## Updating

`latest` is the latest stable release. To update to it:

```bash
docker pull ghcr.io/fclairamb/solidping:latest
docker rm -f solidping
# Run the docker run command again
```

The data lives on the `solidping-data` volume, so it survives the new
container. Migrations run on the first start of the new version.

The container images also enable encryption at rest by default: on the first
start of the new image the server generates a master key at
`/data/encryption.key` (unless one already exists) and encrypts every
credential still stored in plaintext, in place. Back that key file up apart
from the database — losing it loses the encrypted secrets. See
[Security & Encryption](/configuration/security#the-official-container-images-generate-the-key-by-default).

Or with Docker Compose:

```bash
docker compose pull
docker compose up -d
```

### Image tags

| Tag | Content |
|---|---|
| `latest` | The latest stable release, moved on every release |
| `X.Y` (e.g. `0.68`) | The latest patch of a minor version: pin it to upgrade on your own schedule |
| `X.Y.Z` (e.g. `0.68.0`) | One exact release, never moved |
| `nightly` | Built from `main` every night, for testing what comes next. Not for production |

The same tags are published on Docker Hub (`solidping/solidping`).

## Monitor the containers of this host {#monitor-containers}

*Since v0.75.* Mount the Docker socket, add its group to the container, and a
`docker` check can create a check for each container, from its labels or for all
of them:

```yaml
services:
  solidping:
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock:ro
    group_add:
      - "988" # stat -c %g /var/run/docker.sock
```

See [Create checks automatically](../features/discovery.md#automatic-checks) for
the labels and a complete example.

## Browser checks (headless Chrome) {#browser-checks}

The default image is distroless and ships no browser. For
[browser checks](/features/check-types#browser) in a single container, use the
`-chrome` variant, which is the same release on a headless Chrome base:

```bash
docker run -d -p 4000:4000 -v solidping-data:/data ghcr.io/fclairamb/solidping:latest-chrome
```

Tags: `<version>-chrome`, `<major>.<minor>-chrome` and `latest-chrome`. It is
built for `linux/amd64` and `linux/arm64` only (headless Chrome has no riscv64
build) and is 263 MB compressed (measured on arm64 with `docker save`, 0.64.0), against 122 MB for the default
image. No extra flag is needed: no `--shm-size`, no added capability. With
Docker Compose, `docker compose --profile browser up -d` does the same with a
separate Chrome container, see
[Docker Compose](./docker-compose.md#browser-checks-headless-chrome).

The `latest-chrome`, `<major>.<minor>-chrome` and `<version>-chrome` tags of the
latest release are rebuilt every Monday on a fresh pull of the headless Chrome
base, so its OS security updates arrive without waiting for the next SolidPing
release. Pull the image again to get them.

:::warning Trust boundary
The `-chrome` image runs Chrome **without its sandbox** (a default container
gives it none), in the same container and as the same user as the server, so
next to the database and the encryption key in `/data`. A Chrome renderer
exploit served by a checked page would reach all of them. If check authors are
not fully trusted (several organizations, untrusted members) or checks load
third-party pages, run Chrome in a separate container instead: the Compose
`browser` profile, or any headless-shell container reached through
`SP_CHECKERS_BROWSER_CDP_URL`.
:::

## Health Check

The server exposes a health check endpoint:

```bash
curl http://localhost:4000/api/mgmt/health
```

## Next Steps

- [Configuration Guide](/configuration) - All environment variables
- [File Storage](/configuration/file-storage) - Local volume vs. S3 for uploaded blobs
- [Kubernetes Deployment](/installation/kubernetes) - For orchestrated deployments
