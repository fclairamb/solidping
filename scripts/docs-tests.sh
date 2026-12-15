#!/bin/sh
# Runs the tests that read the docs pages (web/docs), and only those. CI calls
# it on a docs-only pull request, which skips the backend and dashboard jobs
# where these tests normally run. Usage, from the repository root:
#
#   scripts/docs-tests.sh go|dash0|status0|all
#
# The test files are found by the path they read, so a new test that reads
# web/docs is picked up without a change here. Finding none is an error: it
# means the pattern rotted, not that there is nothing to run.
set -eu

cd "$(dirname "$0")/.."

# A Go test reaches the docs through a relative path or filepath.Join.
go_pattern='"web", "docs"|\.\./web/docs'
# A dash0 or status0 test joins the path segments.
ts_pattern='"docs", "docs"|web/docs/docs'

run_go() {
	packages=$(grep -rlE --include='*_test.go' "$go_pattern" server |
		xargs -n1 dirname | sort -u | sed 's|^server/|./|')
	if [ -z "$packages" ]; then
		echo "no Go test reads web/docs: the pattern of scripts/docs-tests.sh is stale" >&2
		exit 1
	fi
	echo "Go packages with tests that read the docs pages:"
	echo "$packages" | sed 's/^/  /'
	# shellcheck disable=SC2086
	(cd server && go test -count=1 -short $packages)
}

# run_ts <app directory> <runner command...>
run_ts() {
	app="$1"
	shift
	files=$(cd "$app" && grep -rlE --include='*.test.ts' --include='*.test.tsx' "$ts_pattern" src |
		sed 's|^|./|')
	if [ -z "$files" ]; then
		echo "no test of $app reads web/docs: the pattern of scripts/docs-tests.sh is stale" >&2
		exit 1
	fi
	echo "Tests of $app that read the docs pages:"
	echo "$files" | sed 's/^/  /'
	# shellcheck disable=SC2086
	(cd "$app" && bun install --frozen-lockfile && "$@" $files)
}

case "${1:-all}" in
go) run_go ;;
dash0) run_ts web/dash0 bunx vitest run ;;
status0) run_ts web/status0 bun test ;;
all)
	run_go
	run_ts web/dash0 bunx vitest run
	run_ts web/status0 bun test
	;;
*)
	echo "usage: $0 go|dash0|status0|all" >&2
	exit 2
	;;
esac
