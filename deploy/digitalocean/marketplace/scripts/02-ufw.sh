#!/bin/sh
set -eu
ufw limit ssh
ufw allow http
ufw allow https
ufw allow 4000/tcp
ufw --force enable
