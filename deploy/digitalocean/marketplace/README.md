# SolidPing 1-Click image for the DigitalOcean Marketplace

Packer template of a droplet image: Ubuntu 24.04, SolidPing from the signed package repository
(`pkg.solidping.io`), SQLite under `/var/lib/solidping`, Caddy ready for HTTPS, UFW on.

## What a droplet made from it does

- At the first boot (`files/var/lib/cloud/scripts/per-instance/001_onboot`): sets `SP_BASE_URL`
  to `http://<droplet IP>:4000`, starts SolidPing, which creates its database and generates the
  admin password, then lets root log in over SSH (blocked until then).
- The login banner (`files/etc/update-motd.d/99-one-click`) gives the URL, how to read the
  first-login password, and how to turn on HTTPS.
- `solidping-set-domain status.acme.com` writes the Caddyfile, sets `SP_BASE_URL` to
  `https://status.acme.com`, starts Caddy (Let's Encrypt) and closes port 4000.
- Upgrades come from the package repository: `apt update && apt upgrade`.

Nothing is created at build time: the image holds no database, no password and no key.

## Build

Needs [Packer](https://developer.hashicorp.com/packer/install) and a DigitalOcean API token
with write access. The build creates a temporary `s-1vcpu-1gb` droplet, provisions it, runs
DigitalOcean's cleanup and validation scripts (`90-cleanup.sh`, `99-img-check.sh` from
`digitalocean/marketplace-partners`, pinned by commit), powers it off and snapshots it.

```bash
cd deploy/digitalocean/marketplace
export DIGITALOCEAN_TOKEN=...
packer init .
packer build .
```

The snapshot is named `solidping-24-04-<timestamp>`; `manifest.json` records its id. The
validation output must end with no `[FAIL]`.

## Submit

1. In the [Vendor Portal](https://cloud.digitalocean.com/vendorportal), create the 1-Click App
   (category Monitoring) and pick the snapshot.
2. Software included: SolidPing (the version `solidping version` prints on the build droplet,
   license AGPL-3.0), Caddy, Ubuntu 24.04.
3. Getting started: link https://solidping.io/docs/installation/digitalocean#marketplace-1-click.
4. DigitalOcean reviews the image; a new SolidPing release does not need a new image, since
   droplets upgrade through apt. Rebuild to refresh the base system every few months.
