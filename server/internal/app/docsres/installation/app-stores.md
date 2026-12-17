# App stores and one-click platforms

> SolidPing is listed in the app catalogs of several NAS systems, home-server distributions
> and self-hosting panels. Each listing runs the same published image
> (`ghcr.io/fclairamb/solidping`, also mirrored as `fclairamb/solidping` on Docker Hub) with
> SQLite on a persistent volume, so what the [Docker guide](https://solidping.io/docs/installation/docker.md) says about
> configuration, upgrades and browser checks applies to all of them.

# App Stores and One-Click Platforms

The first login is `admin@solidping.io`. Unless the listing asks you for an admin
password, it is random and printed once in the container log, on the `First login` line:
open the app's logs in your platform to read it. You will be asked to change it.

| Platform | Where to find it |
|---|---|
| TrueNAS Community Edition | **Apps > Discover Apps**, search for **SolidPing** (community train) |
| Unraid | **Apps** tab (Community Applications), search for **SolidPing** |
| TrueCharts (TrueNAS, any Kubernetes) | `solidping` chart on the stable train |
| Dokploy | **Templates**, search for **SolidPing** |
| Easypanel | **Templates**, search for **SolidPing** |
| openmediavault | **Services > Compose > Files > Add from example**, pick **solidping** |
| Portainer | add the [Lissy93 templates](https://github.com/Lissy93/portainer-templates) URL under **Settings > App Templates**, then search for **SolidPing** |
| Home Assistant OS / Supervised | **Settings > Add-ons > Add-on Store**, menu **Repositories**, add `https://github.com/fclairamb/hassio-addons`, then install **SolidPing** ([repository](https://github.com/fclairamb/hassio-addons)) |
| DietPi | `dietpi-software`, **System stats** section, select **SolidPing** |
| Kubernetes | Helm chart at `oci://ghcr.io/fclairamb/charts/solidping`, see [Kubernetes](https://solidping.io/docs/installation/kubernetes.md) |

Platforms without a listing yet have their own guide: [Coolify](https://solidping.io/docs/installation/coolify.md),
[CasaOS / ZimaOS](https://solidping.io/docs/installation/casaos.md), [YunoHost](https://solidping.io/docs/installation/yunohost.md), [Railway](https://solidping.io/docs/installation/railway.md), [DigitalOcean](https://solidping.io/docs/installation/digitalocean.md) and
[Fly.io](https://solidping.io/docs/installation/fly-io.md). On any other platform that runs a Docker image or a compose file,
follow [Docker](https://solidping.io/docs/installation/docker.md) or [Docker Compose](https://solidping.io/docs/installation/docker-compose.md).

## Permissions

ICMP checks need the `NET_RAW` capability. If a platform drops it, ping checks fail while
the other check types keep working: add `NET_RAW` in the app's settings.

The image runs as an unprivileged user. Platforms that create the data directory as root
before the container starts (CasaOS, Railway) need the container to run as root, which
their guides explain.
