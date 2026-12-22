#!/usr/bin/env bash
# Prints the Go packages of one shard of the Postgres test layer, for CI.
#
#   scripts/go-test-shard.sh 1|2|3
#
# The split follows the time each package takes (run 50987424121, seconds of
# package time): internal/db 575, of which internal/db/postgres alone 464;
# handlers and the CLI about 900; the rest about 1050. A package lands in
# shard 3 unless a rule sends it elsewhere, so a new one is always tested.
set -euo pipefail

shard="${1:-}"
case "$shard" in
1 | 2 | 3) ;;
*)
	echo "usage: $0 1|2|3" >&2
	exit 2
	;;
esac

cd "$(dirname "$0")/../server"
go list ./... | awk -v shard="$shard" '
	{ n = 3 }
	/\/server\/internal\/db(\/|$)/ { n = 1 }
	/\/server\/(internal\/handlers|pkg\/cli)(\/|$)/ { n = 2 }
	n == shard'
