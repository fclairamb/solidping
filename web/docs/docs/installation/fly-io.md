---
sidebar_position: 10
title: Fly.io
---

# Fly.io Installation

[Fly.io](https://fly.io/) runs Docker images as Machines with a generated HTTPS domain and
persistent volumes. SolidPing runs there as one Machine straight from the published image,
with SQLite on a volume. Nothing to clone and nothing to build: one `fly.toml` is enough.

For browser checks, use the `ghcr.io/fclairamb/solidping:latest-chrome` image instead (see [Docker](./docker.md#browser-checks)).

## What you get

One Machine, SQLite storage, a volume at `/data` for the database and uploaded files (org
logos, status-page assets, incident screenshots). See [Switch to Postgres](#switch-to-postgres)
to use Postgres instead.

## Deploy

You need the [flyctl CLI](https://fly.io/docs/flyctl/install/) and a Fly account.

Create an empty directory with this `fly.toml` (also in the repository as
[`deploy/fly/server/fly.toml`](https://github.com/solidping/solidping/blob/main/deploy/fly/server/fly.toml)).
Set `app` to a unique name and `SP_BASE_URL` to `https://<app>.fly.dev`:

```toml
app = "my-solidping"
primary_region = "cdg"

[build]
  # The published image. Fly resolves the tag when you deploy, never on a restart.
  image = "ghcr.io/fclairamb/solidping:latest"

[env]
  SP_BASE_URL = "https://my-solidping.fly.dev"

[[mounts]]
  source = "solidping_data"
  destination = "/data"

[http_service]
  internal_port = 4000
  force_https = true
  auto_stop_machines = "off"
  auto_start_machines = true
  min_machines_running = 1

  [[http_service.checks]]
    grace_period = "20s"
    interval = "30s"
    method = "GET"
    path = "/api/mgmt/health"
    timeout = "5s"

[[restart]]
  policy = "always"

[[vm]]
  size = "shared-cpu-1x"
  memory = "512mb"
```

Then, from that directory:

```bash
fly apps create my-solidping
fly volumes create solidping_data --app my-solidping --region cdg --size 1
fly deploy
```

The dashboard is at `https://my-solidping.fly.dev`. The volume must be in the same region as
the Machine (`primary_region`). If the app gets no address on its first deploy, run
`fly ips allocate-v6` and `fly ips allocate-v4 --shared`.

Why these settings:

- The image already stores everything under `/data` (`SP_DB_DIR`, `SP_FILESTORAGE_LOCAL_ROOT`),
  so mounting the volume there is all the storage setup. Fly gives a new volume to the image's
  user (uid 65532), so no root wrapper is needed.
- `auto_stop_machines = "off"` and `min_machines_running = 1` keep the Machine running. Fly's
  default stops idle Machines, and a stopped monitoring tool runs no checks.
- Fly sets no `PORT`: SolidPing listens on `:4000`, which is `internal_port`. The health check
  uses `/api/mgmt/health`.
- A volume lives on one host and is not replicated, so keep a single Machine.

## First login

Sign in with the seeded admin account:

| Email | Password | Org |
|---|---|---|
| `admin@solidping.io` | generated, see below | `default` |

The password is generated at the first start and printed once in the logs: run `fly logs | grep "First login"`
and look for the line starting with `First login`. To choose it yourself, or to
recover a lost one, set the `SP_ADMIN_PASSWORD` variable and restart. See
[Password of the first admin](/configuration/authentication#password-of-the-first-admin).

The first login forces a password change before anything else in the dashboard is
reachable.

## Your own domain

Fly terminates TLS, so leave SolidPing's in-server ACME off.

- **The whole instance on your domain**: run `fly certs add monitoring.acme.com`, create the
  DNS record it prints, and set `SP_BASE_URL = "https://monitoring.acme.com"`.
- **Only a public status page on your domain**, the dashboard staying on `<app>.fly.dev`:
  keep `SP_BASE_URL` on the Fly name, attach `status.acme.com` to the status page as a
  [custom domain](/features/custom-domains) (a `CNAME` to `<app>.fly.dev`), then run
  `fly certs add status.acme.com`. The page is then served at `/` on that host.

## ICMP checks

A Fly Machine allows no unprivileged ping socket, and the image's user has no `CAP_NET_RAW`,
so ICMP checks fail with `operation not permitted`. To run them, build from a two-line
`Dockerfile` next to `fly.toml`:

```dockerfile
FROM ghcr.io/fclairamb/solidping:latest
USER 0
```

and replace the `image = ...` line of `[build]` with `dockerfile = "Dockerfile"`. The Machine
is a single-tenant VM, so root there holds nothing but SolidPing.

## Switch to Postgres

Set the database on the app, with any Postgres you run (Fly's or an external one):

```bash
fly secrets set --app my-solidping \
  SP_DB_TYPE=postgres \
  SP_DB_URL='postgresql://user:password@host:5432/solidping?sslmode=require'
```

Keep the `/data` volume: uploaded files are still stored there.

## Upgrading

Run `fly deploy`. Fly pulls the image only on a deploy, never on a restart, so `latest` stays
on the version of your last deploy until you run it again. To choose when a new minor version
lands, pin one instead (`ghcr.io/fclairamb/solidping:0.78` follows the patch releases of that minor version)
and change it when you upgrade. Database migrations run on startup.

## Next Steps

- [Configuration Guide](/configuration) - All configuration options
- [File Storage](/configuration/file-storage) - Local volume vs. S3 for uploaded blobs
