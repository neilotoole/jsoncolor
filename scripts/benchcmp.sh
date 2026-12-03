#!/usr/bin/env bash
#
# benchcmp.sh compares benchmark results between a base git revision and the
# working tree (including uncommitted changes), and summarizes the difference
# with benchstat.
#
# It builds one test binary per side, then runs them in alternating rounds on
# the same machine, so background load and thermal drift affect both sides
# alike. With the defaults it finishes in about half a minute.
#
# Usage:
#
#   scripts/benchcmp.sh [-b base] [-r regex] [-t benchtime] [-n rounds]
#
#   -b  base revision (default: origin/master)
#   -r  benchmark regex, passed to -test.bench (default: ^BenchmarkEncodeString$)
#   -t  per-benchmark time, passed to -test.benchtime (default: 100ms)
#   -n  number of rounds; benchstat wants at least 6 (default: 6)
#
# Keep the regex narrow: the full suite has hundreds of benchmarks. Note that
# Go matches each "/"-separated level of the regex separately and unanchored,
# so "BenchmarkMarshal/string" also selects "map[string]bool" and the like;
# anchor each level, e.g. "^BenchmarkMarshal$/^string$".
#
# Large "±" values in the output mean the machine was busy during the run (other
# processes compete for the CPU). Alternating rounds still loads both sides
# equally, but small differences will not reach significance: close other
# work, or raise -n.
#
# Code layout can masquerade as a performance change. Each side is a whole
# test binary, so changes to test files, or to unrelated code, move where the
# hot functions land in memory, and that alone can shift a tight loop by ±10%
# in either direction on some CPUs. If a result looks implausible for the
# change, apply just the library change on top of the base revision and
# compare again.
#
# Example, checking an encoder change end to end:
#
#   scripts/benchcmp.sh -r '^(BenchmarkEncodeString|BenchmarkCodeEncoder|BenchmarkCodeMarshal)$'

set -euo pipefail

base="origin/master"
bench='^BenchmarkEncodeString$'
benchtime="100ms"
rounds=6

usage() {
	sed -n '3,/^$/s/^# \{0,1\}//p' "$0"
	exit "${1:-0}"
}

while getopts ':b:r:t:n:h' opt; do
	case "$opt" in
	b) base="$OPTARG" ;;
	r) bench="$OPTARG" ;;
	t) benchtime="$OPTARG" ;;
	n) rounds="$OPTARG" ;;
	h) usage 0 ;;
	*) usage 2 >&2 ;;
	esac
done

root="$(git rev-parse --show-toplevel)"
tmp="$(mktemp -d)"

cleanup() {
	git -C "$root" worktree remove --force "$tmp/base" >/dev/null 2>&1 || true
	rm -rf "$tmp"
}
trap cleanup EXIT

echo "Building base ($base) and head (working tree)..." >&2
git -C "$root" worktree add --quiet --detach "$tmp/base" "$base"
(cd "$tmp/base" && go test -c -o "$tmp/base.test" .)
(cd "$root" && go test -c -o "$tmp/head.test" .)

# Each binary runs from its own source tree, so testdata paths resolve.
run() { # run <side> <dir>
	(cd "$2" && "$tmp/$1.test" -test.run '^$' -test.bench "$bench" \
		-test.benchtime "$benchtime" -test.benchmem -test.count 1) >>"$tmp/$1.txt"
}

for ((i = 1; i <= rounds; i++)); do
	echo "Round $i/$rounds" >&2
	# Alternate which side goes first, to cancel out ordering effects.
	if ((i % 2)); then
		run base "$tmp/base"
		run head "$root"
	else
		run head "$root"
		run base "$tmp/base"
	fi
done

if command -v benchstat >/dev/null 2>&1; then
	benchstat "base=$tmp/base.txt" "head=$tmp/head.txt"
else
	go run golang.org/x/perf/cmd/benchstat@latest "base=$tmp/base.txt" "head=$tmp/head.txt"
fi
