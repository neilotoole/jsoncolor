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
#   scripts/benchcmp.sh [-b base] [-s suite] [-r regex] [-t benchtime]
#                       [-n rounds] [-c cpu] [-x file,...]
#
#   -b  base revision (default: origin/master)
#   -s  a named suite of benchmarks:
#         short  the end-to-end benchmarks: Code* (the encoding/json test
#                corpus, encoded and decoded every way), DecoderStream,
#                DecoderLongString, DecoderToken, UnicodeDecoder, Encode*,
#                MarshalIndent and UnmarshalMethods; for a change that may
#                affect speed
#         long   every top-level benchmark the working tree has, with
#                all its sub-benchmarks, including the per-type Marshal
#                and Unmarshal matrix and Cmp; before a release. A
#                top-level benchmark only the base has is left out: it
#                can't be compared, and some cost far more than they
#                measure, such as v0.10.1's TypeFieldsCache, which leaves
#                a million reflect types on the heap, so each later
#                benchmark's garbage collections slow the base's whole
#                run about fivefold. Benchmarks only the working tree has
#                still run, on its side alone, so against an older base
#                the script warns of them
#   -r  benchmark regex, passed to -test.bench (default: ^BenchmarkEncodeString$)
#   -t  per-benchmark time, passed to -test.benchtime (default: 100ms)
#   -n  number of rounds; benchstat wants at least 6 (default: 6)
#   -c  GOMAXPROCS for the benchmarks, passed to -test.cpu (default: 1)
#   -x  comma-separated test files to leave out of the base build, for a
#       base whose tests no longer compile, such as v0.10.1 with Go 1.27:
#       -x golang_decode_test.go,golang_encode_test.go
#
# The last -s or -r wins. At least one selected benchmark must run on both
# sides, or the script stops with an error; if some do, it warns of any that
# ran on only one side.
#
# With the defaults (100ms, 6 rounds, both sides), on an Apple M-series
# machine: short about 3 minutes; long about 12 against v0.10.1 and 14
# against master (a round is about 66s for the working tree and 49s for
# v0.10.1, plus up to a minute of builds). The release check:
#
#   scripts/benchcmp.sh -b v0.10.1 -x golang_decode_test.go,golang_encode_test.go -s long
#
# Go's default benchtime of 1s is needlessly slow here: these benchmarks
# take nanoseconds to microseconds per operation, so 100ms is already
# hundreds of thousands of iterations, and benchstat gains more from rounds
# than from longer ones. The run's length scales with -t and -n.
#
# Each round prints the load average: timings taken under load are rough,
# though allocation counts aren't affected.
#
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
cpu=1
exclude=""
long=""
sel="-r '$bench'" # the selector, for messages

suite_short='^Benchmark(Code(Encoder|Marshal|Decoder|DecoderReads|Unmarshal|UnmarshalReuse)|DecoderStream|DecoderLongString|DecoderToken|UnicodeDecoder|Encode.*|MarshalIndent|UnmarshalMethods)$'

usage() {
	sed -n '3,/^$/s/^# \{0,1\}//p' "$0"
	exit "${1:-0}"
}

while getopts ':b:s:r:t:n:c:x:h' opt; do
	case "$opt" in
	b) base="$OPTARG" ;;
	s)
		case "$OPTARG" in
		short)
			bench="$suite_short"
			long=""
			;;
		long) long=1 ;;
		*)
			echo "benchcmp: unknown suite '$OPTARG': want short or long" >&2
			exit 2
			;;
		esac
		sel="-s $OPTARG"
		;;
	r)
		bench="$OPTARG"
		long=""
		sel="-r '$OPTARG'"
		;;
	t) benchtime="$OPTARG" ;;
	n) rounds="$OPTARG" ;;
	c) cpu="$OPTARG" ;;
	x) exclude="$OPTARG" ;;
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
if [[ -n "$exclude" ]]; then
	IFS=',' read -ra files <<<"$exclude"
	for f in "${files[@]}"; do
		if [[ "$f" != *_test.go || "$f" == */* || ! -f "$tmp/base/$f" ]]; then
			echo "benchcmp: -x: '$f' is not a test file in the base's root" >&2
			exit 2
		fi
		rm "$tmp/base/$f"
	done
fi
(cd "$tmp/base" && go test -c -o "$tmp/base.test" .)
(cd "$root" && go test -c -o "$tmp/head.test" .)

# long names each of the working tree's top-level benchmarks, so the base
# runs none of its own.
if [[ -n "$long" ]]; then
	list="$("$tmp/head.test" -test.list '^Benchmark' | paste -sd '|' -)"
	if [[ -z "$list" ]]; then
		echo "benchcmp: -s long: the working tree has no benchmarks" >&2
		exit 1
	fi
	bench="^($list)\$"
fi

# Each binary runs from its own source tree, so testdata paths resolve.
run() { # run <side> <dir>
	(cd "$2" && "$tmp/$1.test" -test.run '^$' -test.bench "$bench" \
		-test.benchtime "$benchtime" -test.cpu "$cpu" -test.benchmem \
		-test.count 1) >>"$tmp/$1.txt"
}

# names <side> prints the sorted, unique benchmark names a side reported.
names() {
	awk '/^Benchmark/ { print $1 }' "$tmp/$1.txt" | sort -u
}

# check runs after the first round, so a mismatch fails in seconds rather than
# after every round. benchstat would otherwise print one column, or nothing,
# and exit 0.
check() {
	local base_names head_names shared
	base_names="$(names base)"
	head_names="$(names head)"
	if [[ -z "$base_names" && -z "$head_names" ]]; then
		echo "benchcmp: no benchmark matches $sel on either side" >&2
		exit 1
	fi
	shared="$(comm -12 <(echo "$base_names") <(echo "$head_names"))"
	if [[ -z "$shared" ]]; then
		echo "benchcmp: no benchmark selected by $sel ran on both sides;" \
			"base ($base) may predate them, so select benchmarks both revisions have" >&2
		exit 1
	fi
	local only
	only="$(comm -3 <(echo "$base_names") <(echo "$head_names") | wc -l | tr -d ' ')"
	if ((only > 0)); then
		echo "benchcmp: warning: $only benchmark(s) ran on only one side and cannot be compared" >&2
	fi
}

for ((i = 1; i <= rounds; i++)); do
	echo "Round $i/$rounds (load: $(uptime | sed 's/.*load averages*: //'))" >&2
	# Alternate which side goes first, to cancel out ordering effects.
	if ((i % 2)); then
		run base "$tmp/base"
		run head "$root"
	else
		run head "$root"
		run base "$tmp/base"
	fi
	if ((i == 1)); then
		check
	fi
done

if command -v benchstat >/dev/null 2>&1; then
	benchstat "base=$tmp/base.txt" "head=$tmp/head.txt"
else
	go run golang.org/x/perf/cmd/benchstat@latest "base=$tmp/base.txt" "head=$tmp/head.txt"
fi
