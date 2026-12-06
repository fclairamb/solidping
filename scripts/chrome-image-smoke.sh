#!/usr/bin/env bash
# Smoke test of the -chrome image: starts it as its container user (65532) and
# runs a REAL browser check through the API, so SolidPing's own Chrome launch
# through the image's /usr/local/bin/chrome wrapper (which owns the
# container-safe flags) is exercised. An image whose wrapper lacks them
# ("No usable sandbox") fails here, before anything is pushed.
#
#   scripts/chrome-image-smoke.sh <image> [host-port]
#
# EXPECT_VERSION=0.64.0 also asserts the SolidPing version the image runs
# (/api/mgmt/version), so a tag can never announce another release than it holds.
#
# Needs: bash, docker, curl, jq.
set -euo pipefail

IMAGE=${1:?usage: chrome-image-smoke.sh <image> [host-port]}
PORT=${2:-4000}
NAME=sp-chrome-smoke
ADMIN_PASSWORD='Smoke-Test-Pw-1-2026!'
NEW_PASSWORD='Smoke-Test-Pw-2-2026!'
BASE="http://localhost:$PORT"

cleanup() {
    local rc=$?
    if [ "$rc" -ne 0 ]; then docker logs --tail 80 "$NAME" 2>&1 || true; fi
    docker rm -f "$NAME" > /dev/null 2>&1 || true
    exit "$rc"
}
trap cleanup EXIT

docker rm -f "$NAME" > /dev/null 2>&1 || true
docker run -d --name "$NAME" -p "$PORT:4000" -e SP_ADMIN_PASSWORD="$ADMIN_PASSWORD" "$IMAGE" > /dev/null

for _ in $(seq 1 60); do
    curl -sf "$BASE/api/mgmt/health" > /dev/null && break
    sleep 1
done
curl -sf "$BASE/api/mgmt/health"; echo
docker exec "$NAME" /app/solidping healthcheck
GOT_VERSION=$(curl -sf "$BASE/api/mgmt/version" | jq -r .version)
echo "solidping version: $GOT_VERSION"
if [ -n "${EXPECT_VERSION:-}" ]; then [ "${GOT_VERSION#v}" = "${EXPECT_VERSION#v}" ]; fi
ENV_LIST=$(docker inspect "$NAME" --format '{{.Config.Env}}')
[[ "$ENV_LIST" == *SP_CHECKERS_BROWSER_CHROME_PATH=/usr/local/bin/chrome* ]]
echo "container user: $(docker inspect "$NAME" --format '{{.Config.User}}')"

# Forced first-login password rotation, then a browser check on the local health URL.
login() {
    curl -sf -X POST -H 'Content-Type: application/json' \
        -d "{\"org\":\"default\",\"email\":\"admin@solidping.io\",\"password\":\"$1\"}" \
        "$BASE/api/v1/auth/login" | jq -r .accessToken
}
TOKEN=$(login "$ADMIN_PASSWORD")
curl -sf -X POST -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
    -d "{\"currentPassword\":\"$ADMIN_PASSWORD\",\"newPassword\":\"$NEW_PASSWORD\"}" \
    "$BASE/api/v1/auth/change-password" > /dev/null
TOKEN=$(login "$NEW_PASSWORD")
[ -n "$TOKEN" ] && [ "$TOKEN" != null ]

CHECK=$(curl -sf -X POST -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
    -d '{"name":"chrome smoke","slug":"chrome-smoke","type":"browser","period":"00:01:00","config":{"url":"http://localhost:4000/api/mgmt/health","timeout":"30s"}}' \
    "$BASE/api/v1/orgs/default/checks" | jq -r .uid)
[ -n "$CHECK" ] && [ "$CHECK" != null ]

STATUS=""
for _ in $(seq 1 90); do
    STATUS=$(curl -sf -H "Authorization: Bearer $TOKEN" \
        "$BASE/api/v1/orgs/default/results?checkUid=$CHECK&periodType=raw&limit=1" |
        jq -r '.data[0].status // empty')
    # "created" is the placeholder row written with the check: wait for a verdict.
    case "$STATUS" in up | down | timeout | error) break ;; esac
    sleep 2
done
echo "browser check status: ${STATUS:-none}"
if [ "$STATUS" != up ]; then
    # The status alone hid "No usable sandbox!" in the first failed run.
    curl -sf -H "Authorization: Bearer $TOKEN" \
        "$BASE/api/v1/orgs/default/results?checkUid=$CHECK&periodType=raw&limit=1&with=output" |
        jq '.data[0].output'
    exit 1
fi
echo "smoke test passed"
