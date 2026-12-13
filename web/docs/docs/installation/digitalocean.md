---
sidebar_position: 9.5
title: DigitalOcean
---

# DigitalOcean Installation

Two ways to run SolidPing on DigitalOcean (a [Marketplace 1-Click droplet](#marketplace-1-click) is coming):

| | [App Platform](#app-platform) | [Droplet](#droplet-with-sqlite) |
|---|---|---|
| Setup | One click | Paste a script when creating the droplet |
| Database | Managed PostgreSQL (App Platform has no persistent disk) | SQLite on the droplet's disk |
| Uploaded files | Lost at each redeploy, unless stored in Spaces | On the droplet's disk |
| HTTPS | Generated domain, automatic | With your own domain, through Caddy |
| Cost (list price) | about $12 a month | from $4 a month |

## App Platform

[DigitalOcean App Platform](https://www.digitalocean.com/products/app-platform) runs SolidPing
from the published image, with a generated HTTPS domain and a managed PostgreSQL database.

[![Deploy to DigitalOcean](https://www.deploytodo.com/do-btn-blue.svg)](https://cloud.digitalocean.com/apps/new?repo=https://github.com/fclairamb/solidping/tree/main)

### What you get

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

### Deploy with the button

1. Click **Deploy to DigitalOcean** above and sign in.
2. Pick a region, review the resources, and click **Create App**.
3. Wait for the first deployment to finish, then open the app's URL.

### Deploy from the dashboard, without the button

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

### First login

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

### Keep uploaded files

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

### Production database

A dev database is fine to try SolidPing and for small installs. For backups, standby nodes and
more connections, create a managed PostgreSQL cluster, attach it to the app, and point
`SP_DB_URL` at it (`${<cluster-name>.DATABASE_URL}`).

### Upgrading

With the button, the version is the tag in `deploy/digitalocean/Dockerfile` of the branch the
app was created from. To pin your own version, change the source of the service to the
**Container image** `ghcr.io/fclairamb/solidping` with the tag you want (`0.68` follows patch
releases of 0.68) and redeploy. Database migrations run on startup.

## Droplet with SQLite

A droplet is a plain virtual machine with its own disk, so SolidPing keeps its default setup
there: SQLite and uploaded files under `/var/lib/solidping`, installed from the signed Ubuntu
package by the [Linux install script](./linux.md).

1. **Create Droplet**, image **Ubuntu 24.04 (LTS) x64**. The smallest size (512 MB) is enough
   for a few hundred checks, see [Resource usage](./resource-usage.md).
2. Under **Advanced Options**, tick **Add Initialization scripts (free)** and paste:

   ```sh
   #!/bin/sh
   # SolidPing on a DigitalOcean droplet: https://solidping.io/docs/installation/digitalocean
   # Optional: a domain whose A record points at this droplet. With it, Caddy
   # serves SolidPing over HTTPS (Let's Encrypt). Empty: http://<droplet IP>:4000
   DOMAIN=

   set -eu
   curl -fsSL https://solidping.io/install.sh | sh -s -- --no-start --port 4000
   if [ -n "$DOMAIN" ]; then
     url="https://$DOMAIN"
     apt-get install -y caddy
     printf '%s {\n\treverse_proxy localhost:4000\n}\n' "$DOMAIN" >/etc/caddy/Caddyfile
     systemctl restart caddy
   else
     ip="$(curl -fsS http://169.254.169.254/metadata/v1/interfaces/public/0/ipv4/address)"
     url="http://$ip:4000"
   fi
   echo "SP_BASE_URL=$url" >>/var/lib/solidping/config.env
   systemctl enable --now solidping
   ```

   Set `DOMAIN` to serve SolidPing over HTTPS on your own domain: create its `A` record,
   pointing at the droplet's IP, as soon as the droplet has one. Leave it empty to reach
   SolidPing on `http://<droplet IP>:4000`.
3. Create the droplet. The script runs at the first boot and takes about a minute.

The first login is the same as on any Linux install: the generated password is in the logs,
`journalctl -u solidping | grep "First login"` over SSH (or the droplet's **Console**).

With a domain, close port 4000 to the outside with a
[Cloud Firewall](https://docs.digitalocean.com/products/networking/firewalls/) that allows
only 22, 80 and 443. Turn on droplet **Backups** to keep copies of the SQLite database.

Upgrades come with the system's: `apt update && apt upgrade`. Ubuntu's unattended upgrades
only apply security updates by default, so they leave SolidPing alone.

## Marketplace 1-Click

A SolidPing 1-Click droplet for the DigitalOcean Marketplace is built from
[`deploy/digitalocean/marketplace`](https://github.com/fclairamb/solidping/tree/main/deploy/digitalocean/marketplace)
and awaits DigitalOcean's review. It is the droplet above, prepared in advance:

- SolidPing starts at the first boot on `http://<droplet IP>:4000`, with SQLite.
- The SSH login banner gives the address and the command that prints the first-login password.
- `solidping-set-domain status.acme.com` turns on HTTPS for a domain that points at the droplet
  (Caddy, Let's Encrypt) and closes port 4000.
- The UFW firewall allows only 22, 80, 443 and 4000.

## Next Steps

- [Configuration Guide](/configuration) - All configuration options
- [Database](/configuration/database) - SQLite and PostgreSQL settings
