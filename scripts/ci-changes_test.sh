#!/usr/bin/env bash
# Self-test for scripts/ci-changes.sh.
set -euo pipefail
cd "$(dirname "$0")/.."

failed=0
# expect <flags that must be on, space-separated, "none" or "all"> <file>...
expect() {
	local want="$1" got
	shift
	got=$(printf '%s\n' "$@" | scripts/ci-changes.sh | sed -n 's/=true$//p' | sort | tr '\n' ' ')
	case "$want" in
	none) want="" ;;
	all) want="$ALL" ;;
	*) want=$(tr ' ' '\n' <<<"$want" | sort | tr '\n' ' ') ;;
	esac
	if [[ "$got" != "$want" ]]; then
		echo "FAIL: $*: expected [$want], got [$got]" >&2
		failed=1
	fi
}
ALL=$(scripts/ci-changes.sh --all | sed -n 's/=true$//p' | sort | tr '\n' ' ')
[[ "$(wc -w <<<"$ALL")" -ge 9 ]] || { echo "FAIL: --all turns on [$ALL] only" >&2; exit 1; }

expect none wiki/README.md specs/todos/2026-01-01-01-x.md AGENTS.md web/dash0/AGENTS.md
expect "docs outside" web/docs/docs/intro.md
expect "app outside web" web/dash0/src/main.tsx
expect "app outside" web/status0/src/main.tsx
expect "app server web" server/internal/handlers/checks/service.go
expect "server web" server/internal/handlers/checks/service_test.go
expect "app docs server web" server/internal/app/openapi/openapi.yaml
expect "app server upgrade web" server/internal/db/postgres/migrations/999_x.up.sql
expect "server web" server/internal/db/service_test.go
expect "app packaging platform server upgrade web" server/go.mod
expect "app packaging outside" Dockerfile

# Judged on the name, then on the content (build constraint or system package).
expect "app platform server web" server/internal/foo/deleted_windows.go
expect "app platform server web" server/internal/checkers/checkjs/isolation.go

# The groups add up, and the Go suite replaces the `outside` tests.
expect "app docs server web" server/internal/handlers/checks/service.go web/docs/docs/intro.md web/dash0/src/main.tsx

# Unknown, empty, or the pipeline itself: everything.
expect all some-new-folder/file
expect all ""
expect all .github/workflows/ci.yml
expect all wiki/README.md .github/actions/go-cache/action.yml
expect none .github/workflows/nightly.yml

[[ "$failed" == 0 ]] || exit 1
echo "ci-changes.sh self-test ok"
