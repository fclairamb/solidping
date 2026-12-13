#!/bin/sh
# Installs SolidPing from the signed package repository, without starting it:
# the database and the admin password are created at the first boot of each
# droplet, never in the image.
set -eu

curl -fsSL https://solidping.io/install.sh | sh -s -- --no-start --port 4000
systemctl disable solidping

# Caddy serves HTTPS once a domain is set with solidping-set-domain.
systemctl disable --now caddy

chmod 0755 /usr/local/bin/solidping-set-domain \
  /etc/update-motd.d/99-one-click \
  /var/lib/cloud/scripts/per-instance/001_onboot

# Nothing may be left from the build: a database here would be shared by
# every droplet made from the image.
rm -f /var/lib/solidping/*.db /var/lib/solidping/*.db-*
