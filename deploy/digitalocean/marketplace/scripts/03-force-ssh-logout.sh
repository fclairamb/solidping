#!/bin/sh
# Keeps root out until the first-boot script has run (it removes this block).
# From https://github.com/digitalocean/marketplace-partners (Apache 2.0).
set -eu
cat >>/etc/ssh/sshd_config <<EOM
Match User root
        ForceCommand echo "Please wait while we get your droplet ready..."
EOM
