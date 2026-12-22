#!/usr/bin/env bash
# Backend coverage helper (spec 2026-09-29-06).
#
#   scripts/coverage.sh filter <out.out> <in.out>...  drop generated/vendored code, merge the profiles
#   scripts/coverage.sh total  <profile.out>         print the total percentage (number only)
#   scripts/coverage.sh gate   <profile.out>         compare the total against $COVERAGE_MIN
#   scripts/coverage.sh badge  <profile.out>         print the shields.io endpoint JSON (spec 2026-09-29-10)
#
# The profile comes from `go test -coverprofile -coverpkg=./...`, so every
# package's test binary writes a line for every block of every package. `filter`
# keeps one line per block (covered when ANY binary hit it), which takes the
# profile from about 150 MB to a few and does not change the total.

set -euo pipefail

# Paths (relative to the server/ module) excluded from the measurement:
#   pkg/client      oapi-codegen output
#   third_party     vendored forks (grdp)
#   *_generated.go / mock_*.go / *_mock.go  other generated or mock code
EXCLUDE_RE='/server/(pkg/client|third_party)/|_generated\.go:|/mock_[^/]*\.go:|_mock\.go:'

usage() {
  echo "usage: $0 filter <out> <in>... | total <profile> | gate <profile> | badge <profile>" >&2
  exit 2
}

cmd="${1:-}"
case "$cmd" in
  filter)
    [[ $# -ge 3 ]] || usage
    out="$2"
    shift 2
    cat "$@" | grep -vE "$EXCLUDE_RE" | awk '
      /^mode:/ { if (!mode) { mode = $0; print } next }
      { block = $1 " " $2 }
      !(block in hit) { order[++n] = block; hit[block] = 0 }
      $3 > hit[block] { hit[block] = $3 }
      END { for (i = 1; i <= n; i++) print order[i], hit[order[i]] }' > "$out"
    ;;
  total)
    [[ $# -eq 2 ]] || usage
    go tool cover -func="$2" | awk '/^total:/ {gsub("%","",$3); print $3}'
    ;;
  gate)
    [[ $# -eq 2 ]] || usage
    total="$(go tool cover -func="$2" | awk '/^total:/ {gsub("%","",$3); print $3}')"
    min="${COVERAGE_MIN:-87}"
    line="Backend coverage: ${total}% (minimum ${min}%)"
    echo "$line"
    if [[ -n "${GITHUB_STEP_SUMMARY:-}" ]]; then
      echo "### $line" >> "$GITHUB_STEP_SUMMARY"
    fi
    if awk -v t="$total" -v m="$min" 'BEGIN { exit !(t+0 < m+0) }'; then
      echo "::error::Backend coverage ${total}% is below the minimum ${min}% (COVERAGE_MIN)"
      exit 1
    fi
    ;;
  badge)
    [[ $# -eq 2 ]] || usage
    [[ -s "$2" ]] || { echo "coverage profile missing or empty: $2" >&2; exit 1; }
    total="$(go tool cover -func="$2" | awk '/^total:/ {gsub("%","",$3); print $3}')"
    [[ "$total" =~ ^[0-9]+(\.[0-9]+)?$ ]] || { echo "cannot read a coverage total from $2" >&2; exit 1; }
    min="${COVERAGE_MIN:-87}"
    color="$(awk -v t="$total" -v m="$min" 'BEGIN { if (t+0 >= m+0) print "brightgreen"; else if (t+0 >= m-5) print "yellow"; else print "red" }')"
    printf '{"schemaVersion":1,"label":"coverage","message":"%s%%","color":"%s"}\n' "$total" "$color"
    ;;
  *)
    usage
    ;;
esac
