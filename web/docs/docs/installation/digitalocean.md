---
sidebar_position: 9.5
title: DigitalOcean
---

# DigitalOcean Installation

[DigitalOcean App Platform](https://www.digitalocean.com/products/app-platform) runs SolidPing
from the published image, with a generated HTTPS domain and a managed PostgreSQL database.

[![Deploy to DigitalOcean](https://www.deploytodo.com/do-btn-blue.svg)](https://cloud.digitalocean.com/apps/new?repo=https://github.com/fclairamb/solidping/tree/main)

## What you get

The button reads [`.do/deploy.template.yaml`](https://github.com/fclairamb/solidping/blob/main/.do/deploy.template.yaml)
and creates:

| Component | What it is | Cost (list price) |
|---|---|---|
| `solidping` service | One container, 1 vCPU and 512 MB of memory, health-checked on `/api/mgmt/health` | about $5 a month |
| `db` | A dev PostgreSQL database | about $7 a month |

App Platform has no persistent volume, so SolidPing uses PostgreSQL there instead of its
default SQLite file. `SP_BASE_URL` is set to the app's URL for you.

The service is built from [`deploy/digitalocean/Dockerfile`](https://github.com/fclairamb/solidping/blob/main/deploy/digitalocean/Dockerfile),
a one-line `FROM ghcr.io/fclairamb/solidping:0.68`: the button only accepts a Git source, so
the build pulls the released image rather than compiling SolidPing.

## Deploy with the button

1. Click **Deploy to DigitalOcean** above and sign in.
2. Pick a region, review the resources, and click **Create App**.
3. Wait for the first deployment to finish, then open the app's URL.

## Deploy from the dashboard, without the button

1. **Create App**, then choose **Container image** as the source.
2. Registry **GitHub Container Registry**, repository `fclairamb/solidping`, tag `0.68`.
3. Set the HTTP port to `4000` and the health check path to `/api/mgmt/health`.
4. Add a **Dev Database** (PostgreSQL), named `db`.
5. In the service's environment variables, add:

   | Variable | Value |
   |---|---|
   | `SP_BASE_URL` | `${APP_URL}` |
   | `SP_DB_TYPE` | `postgres` |
   | `SP_DB_URL` | `${db.DATABASE_URL}` |

## First login

Sign in with the seeded admin account:

| Email | Password | Org |
|---|---|---|
| `admin@solidping.io` | generated, see below | `default` |

The password is generated at the first start and printed once in the logs: open the app's
**Runtime Logs** in DigitalOcean (or run `doctl apps logs <app-id> --type run | grep "First login"`)
and look for the line starting with `First login`. To choose it yourself, or to recover a lost
one, add an `SP_ADMIN_PASSWORD` variable (type **Encrypted**) and redeploy. See
[Password of the first admin](/configuration/authentication#password-of-the-first-admin).

The first login forces a password change before anything else in the dashboard is reachable.

## Keep uploaded files

The database survives redeploys, but the container's disk does not. Uploaded files (org
logos, status-page assets, incident screenshots) are lost at each deployment unless they go to
object storage. Create a [Spaces](https://www.digitalocean.com/products/spaces) bucket and a
Spaces access key, then add these variables to the service:

| Variable | Value |
|---|---|
| `SP_FILESTORAGE_TYPE` | `s3` |
| `SP_FILESTORAGE_S3_BUCKET` | your bucket name |
| `SP_FILESTORAGE_S3_REGION` | the bucket's region, e.g. `fra1` |
| `SP_FILESTORAGE_S3_ENDPOINT` | `https://fra1.digitaloceanspaces.com` |
| `SP_FILESTORAGE_S3_ACCESS_KEY` | the access key (type **Encrypted**) |
| `SP_FILESTORAGE_S3_SECRET_KEY` | the secret key (type **Encrypted**) |

See [File Storage](/configuration/file-storage) for the details.

## Production database

A dev database is fine to try SolidPing and for small installs. For backups, standby nodes and
more connections, create a managed PostgreSQL cluster, attach it to the app, and point
`SP_DB_URL` at it (`${<cluster-name>.DATABASE_URL}`).

## Upgrading

With the button, the version is the tag in `deploy/digitalocean/Dockerfile` of the branch the
app was created from. To pin your own version, change the source of the service to the
**Container image** `ghcr.io/fclairamb/solidping` with the tag you want (`0.68` follows patch
releases of 0.68) and redeploy. Database migrations run on startup.

## Next Steps

- [Configuration Guide](/configuration) - All configuration options
- [Database](/configuration/database) - SQLite and PostgreSQL settings
