#!/usr/bin/env bash
# Decides which CI jobs a pull request needs, from the files it changes.
#
#   scripts/ci-changes.sh < changed-files    one path per line, from the repository root
#   scripts/ci-changes.sh --all              everything (push to main, unknown change set)
#
# Prints `name=true|false` lines, which ci.yml appends to $GITHUB_OUTPUT:
#
#   server     lint and Go test suite
#   app        dash0 and status0 builds, binary, E2E
#   web        dash0 unit tests, e2e type-check and lint
#   docs       docs site build
#   outside    the few Go, dash0 and status0 tests that read files of other
#              folders, when the full suites do not run
#   platform   Windows, macOS and Linux service jobs, cross-compile
#   upgrade    boot HEAD on the database of the released versions
#   packaging  release packaging and Docker dependency stages
#   aur        AUR package
#   helm       Helm chart lint
#
# A path that no rule names turns everything on: a new folder is tested in full
# until someone says otherwise here. A push to main always runs everything, so
# a wrong "false" is caught right after the merge. Tests: ci-changes_test.sh.
set -euo pipefail

FLAGS=(server app web docs outside platform upgrade packaging aur helm)
declare -A on
for flag in "${FLAGS[@]}"; do on[$flag]=false; done

enable() {
	local flag
	for flag in "$@"; do on[$flag]=true; done
}

# A Go file that builds differently per system: by its name, its build
# constraint, or the system packages it imports. A deleted file is judged on
# its name only.
is_platform_go() {
	case "$1" in
	*_windows.go | *_darwin.go | *_linux.go | *_freebsd.go | *_unix.go | *_other.go) return 0 ;;
	*_windows_test.go | *_darwin_test.go) return 0 ;;
	*_test.go) return 1 ;;
	esac
	[[ -f "$1" ]] && grep -qE '^//go:build|"(syscall|golang\.org/x/sys/[a-z]+)"' "$1"
}

classify() {
	local file="$1"
	case "$file" in
	# Read by tests in server/, whatever their folder.
	wiki/slack/* | wiki/api-specification/* | wiki/conventions/runners.md) enable outside ;;
	# Notes for people and agents. The size limits of AGENTS.md are checked by
	# the repo-checks job, which always runs.
	wiki/* | specs/* | .claude/* | .vscode/* | .zed/* | .superset/*) ;;
	AGENTS.md | CLAUDE.md | */AGENTS.md | */CLAUDE.md) ;;
	LICENSE | SECURITY.md | CONTRIBUTING.md | CODE_OF_CONDUCT.md | AI-DECLARATION.md | glama.json) ;;
	release-please-config.json | .release-please-manifest.json | server.json | codecov.yml | crowdin.yml) ;;
	.github/ISSUE_TEMPLATE/* | .github/pull_request_template.md | .github/renovate.json) ;;
	# Only ci.yml and the actions it uses run in this pipeline.
	.github/workflows/ci.yml | .github/actions/*) enable "${FLAGS[@]}" ;;
	.github/workflows/*) ;;
	README.md | .env.example) enable outside ;;
	CHANGELOG.md) enable outside docs ;;

	web/docs/*) enable outside docs ;;
	web/dash0/*) enable outside app web ;;
	web/status0/*) enable outside app ;;

	server/go.mod | server/go.sum) enable server app platform upgrade packaging ;;
	server/internal/app/openapi/*) enable server app docs ;;
	server/internal/db/* | server/internal/crypto/* | server/internal/credmigrate/* | \
		server/internal/config/* | server/internal/systemconfig/*)
		enable server
		[[ "$file" == *_test.go ]] || enable app upgrade
		;;
	server/internal/checkers/checkhost/* | server/internal/sysinfo/*) enable server app platform ;;
	server/*_test.go) enable server ;;
	server/cmd_service* | server/main.go) enable server app platform upgrade ;;
	server/* | plugins/*) enable server app ;;

	Dockerfile | Dockerfile.*) enable outside packaging ;;
	docker-compose.dev.yml) enable outside docs app ;;
	docker-compose*) enable outside docs ;;
	deploy/aur/*) enable outside aur ;;
	deploy/helm/*) enable outside helm ;;
	deploy/* | .do/* | examples/*) enable outside docs ;;

	scripts/upgrade-test.sh) enable upgrade ;;
	scripts/check-docs-media.sh) enable docs ;;
	scripts/docs-tests.sh) enable outside ;;
	scripts/ci-changes_test.sh | scripts/check-agent-docs*) ;;

	*) enable "${FLAGS[@]}" ;;
	esac

	if [[ "$file" == server/*.go ]] && is_platform_go "$file"; then enable platform; fi
}

if [[ "${1:-}" == "--all" ]]; then
	enable "${FLAGS[@]}"
else
	seen=false
	while IFS= read -r file; do
		[[ -n "$file" ]] || continue
		seen=true
		classify "$file"
	done
	# An empty list means nobody told us what changed, not that nothing did.
	if [[ "$seen" == false ]]; then enable "${FLAGS[@]}"; fi
fi

# The packaging job packages the binary of the build job.
if [[ "${on[packaging]}" == true ]]; then enable app; fi
# The Go suite already holds the Go tests that read other folders, and dash0
# has one test that reads server/.
if [[ "${on[server]}" == true ]]; then
	enable web
	on[outside]=false
fi

for flag in "${FLAGS[@]}"; do echo "$flag=${on[$flag]}"; done
