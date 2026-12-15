#!/usr/bin/env bash
# Image-level check of the ICMP file capability (issue #1501).
# Usage: scripts/check-image-icmp.sh [image]   (default: solidping:latest, see `make docker-build`)
#
#  1. restrictive ping_group_range: the worker still has ICMP (the binary raises
#     its CAP_NET_RAW file capability), so no "ICMP checks cannot run" warning;
#  2. --cap-drop=ALL: the container still starts (no EPERM at exec) and is
#     healthy, it just has no ICMP;
#  3. no-new-privileges: starts; ICMP depends on the runtime (whether it honours
#     file capabilities under no_new_privs), so only the start is checked.
set -euo pipefail

image="${1:-solidping:latest}"
warn="ICMP checks cannot run"
name="sp-icmp-check-$$"
trap 'docker rm -f "$name" >/dev/null 2>&1 || true' EXIT

run() { # run <expect-icmp yes|no|any> <docker run args...>
  local expect="$1"; shift
  docker rm -f "$name" >/dev/null 2>&1 || true
  docker run -d --name "$name" -e SP_RUNMODE=test "$@" "$image" >/dev/null
  for _ in $(seq 1 60); do
    [ "$(docker inspect -f '{{.State.Running}}' "$name")" = true ] || break
    docker logs "$name" 2>&1 | grep -q "$warn" && break
    docker exec "$name" /app/solidping healthcheck >/dev/null 2>&1 && break
    sleep 1
  done
  [ "$(docker inspect -f '{{.State.Running}}' "$name")" = true ] \
    || { echo "FAIL ($*): container did not start"; docker logs "$name"; exit 1; }
  # The probe runs lazily, at the first worker report: poll for its warning.
  got=yes
  for _ in $(seq 1 30); do
    if docker logs "$name" 2>&1 | grep -q "$warn"; then got=no; break; fi
    sleep 1
  done
  [ "$expect" = any ] || [ "$got" = "$expect" ] || { echo "FAIL ($*): icmp=$got, expected $expect"; docker logs "$name"; exit 1; }
  echo "ok ($*): icmp=$got"
}

run yes --sysctl net.ipv4.ping_group_range="1 0"
run no --sysctl net.ipv4.ping_group_range="1 0" --cap-drop=ALL
run any --sysctl net.ipv4.ping_group_range="1 0" --security-opt no-new-privileges
