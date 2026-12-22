#!/bin/sh
# Runs the tests that read files outside their own folder, and only those. CI
# calls it on a pull request that skips the backend or dashboard jobs where
# these tests normally run. Usage, from the repository root:
#
#   scripts/docs-tests.sh go        Go tests that read a file outside server/
#                                   (docs, dashboards, README, Dockerfile)
#   scripts/docs-tests.sh dash0     dash0 tests that read web/docs
#   scripts/docs-tests.sh status0   status0 tests that read web/docs
#   scripts/docs-tests.sh all
#
# The test files are found by the path they read, so a new test is picked up
# without a change here. Finding none is an error: it means the pattern rotted,
# not that there is nothing to run.
set -eu

cd "$(dirname "$0")/.."

# A dash0 or status0 test joins the path segments.
ts_pattern='"docs", "docs"|web/docs/docs'

# Go test files with a path that climbs out of server/: more ".." segments than
# the package is deep. The root package only names such paths as bad input.
outside_files() {
	find server -name '*_test.go' -not -path '*/third_party/*' -exec awk '
		FNR == 1 { depth = gsub("/", "/", FILENAME); found = 0 }
		found { next }
		{
			line = $0
			gsub(/"\.\.", /, "../", line)
			gsub(/"\.\."\)/, "../", line)
			while (match(line, /(\.\.\/)+/)) {
				if (depth > 1 && RLENGTH / 3 >= depth) {
					print FILENAME
					found = 1
					break
				}
				line = substr(line, RSTART + RLENGTH)
			}
		}' {} + | sort
}

# The same files, plus those of the same package that call a function one of
# them defines (a shared repoRoot helper).
outside_files_and_callers() {
	outside_files | while read -r file; do
		echo "$file"
		helpers=$(sed -nE 's/^func ([a-z][A-Za-z0-9_]*)\(.*/\1/p' "$file" | paste -sd '|' -)
		if [ -n "$helpers" ]; then
			grep -lE "(^|[^A-Za-z0-9_.])($helpers)\(" "$(dirname "$file")"/*_test.go || true
		fi
	done | sort -u
}

run_go() {
	files=$(outside_files_and_callers)
	if [ -z "$files" ]; then
		echo "no Go test reads a file outside server/: the pattern of scripts/docs-tests.sh is stale" >&2
		exit 1
	fi
	echo "Go test files that read outside server/, and their callers:"
	echo "$files" | sed 's/^/  /'
	packages=$(echo "$files" | xargs -n1 dirname | sort -u | sed 's|^server/|./|')
	# shellcheck disable=SC2086
	tests=$(sed -nE 's/^func (Test[A-Za-z0-9_]*)\(.*/\1/p' $files | sort -u | paste -sd '|' -)
	# shellcheck disable=SC2086
	(cd server && go test -count=1 -short -run "^($tests)\$" $packages)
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
