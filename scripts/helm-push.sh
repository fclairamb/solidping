#!/usr/bin/env bash
# Push a packaged chart to an OCI registry, retrying on failure.
#
# Helm uploads the manifest, then tags it by digest. ghcr.io sometimes does not
# see the manifest it has just accepted and the push fails with
# `failed to perform "Tag" on destination: sha256:...: not found`
# (v0.74.0 and v0.75.0). Pushing the same archive again is safe.
#
# Usage: scripts/helm-push.sh <chart.tgz> <oci://registry/path>
set -euo pipefail

chart="$1"
destination="$2"
attempts=5
delay="${HELM_PUSH_RETRY_DELAY:-10}"

for attempt in $(seq 1 "$attempts"); do
  if helm push "$chart" "$destination"; then
    exit 0
  fi
  if [ "$attempt" -lt "$attempts" ]; then
    echo "::warning::helm push attempt $attempt failed; retrying in $((attempt * delay))s"
    sleep $((attempt * delay))
  fi
done

echo "::error::helm push to $destination failed after $attempts attempts"
exit 1
