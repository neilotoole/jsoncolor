# Contributing to jsoncolor

Thanks for your interest in improving `jsoncolor`! This document covers how to
get set up, what's expected of a change, and how releases work.

## Background

`jsoncolor` is a drop-in replacement for the standard library's `encoding/json`
that emits colorized JSON. It is layered onto a fork of
[`segmentio/encoding`](https://github.com/segmentio/encoding); much of the code
(and many of the tests) is inherited from that project. See
[`SEGMENTIO_README.md`](SEGMENTIO_README.md) for the upstream documentation.

## Prerequisites

- Go **1.27** or newer (see the `go` directive in [`go.mod`](go.mod)).
- [`golangci-lint`](https://golangci-lint.run) v2 (CI runs v2.15.0).

## Development

```shell
go build ./...
go test ./...
golangci-lint run ./...
```

Run the encoding benchmark behind the README table with:

```shell
go test -run='^$' -bench='^BenchmarkEncode$' -benchtime=5s
```

The full suite has hundreds of benchmarks and takes several minutes at the
default `-benchtime`, so select the ones you need. To check whether a change
affects performance, compare the working tree against `master` with
[`scripts/benchcmp.sh`](scripts/benchcmp.sh). It runs both sides in
alternating rounds and summarizes them with
[`benchstat`](https://pkg.go.dev/golang.org/x/perf/cmd/benchstat), with a
100ms benchtime and one CPU. At least one selected benchmark must run on both
sides, or the script stops with an error; if some do, it warns of any that ran
on only one side. Two named suites cover the common cases: `short` (about 3
minutes) for a change that may affect speed, and `long` before a release:
every top-level benchmark the working tree has, with its sub-benchmarks
(about 12 minutes against v0.10.1, 14 against `master`). A top-level
benchmark only the base has can't be compared, so `long` leaves it out;
against v0.10.1, the script warns of the benchmarks only the working tree
has. For example:

```shell
scripts/benchcmp.sh                     # string encoding (BenchmarkEncodeString)
scripts/benchcmp.sh -s short            # end-to-end encode and decode benchmarks
scripts/benchcmp.sh -s long             # every benchmark the working tree has
scripts/benchcmp.sh -r '^(BenchmarkEncodeString|BenchmarkCodeEncoder|BenchmarkCodeMarshal)$'
scripts/benchcmp.sh -b v0.10.1 -s long -x golang_decode_test.go,golang_encode_test.go
scripts/benchcmp.sh -h                  # options: base, suite, regex, benchtime, rounds, cpu, exclude
```

The `-x` option leaves test files out of the base build, for a base whose
tests no longer compile with the current Go, as v0.10.1's don't with Go 1.27.

## Submitting a change

1. Fork the repository and create a topic branch.
2. Make your change with accompanying tests. New behavior should be covered;
   bug fixes should include a regression test.
3. Ensure `go build ./...`, `go test ./...`, and `golangci-lint run ./...` all
   pass locally.
4. Add a bullet to the `## CHANGELOG` section of [`README.md`](README.md) under
   the current (unreleased) version heading, referencing the issue or PR number.
5. Open a pull request against `master`. CI must pass, and the branch requires
   one approving review before it can be merged.

Please keep pull requests focused; unrelated refactors are much easier to review
as separate PRs.

## Reporting bugs and requesting features

Use the GitHub [issue tracker](https://github.com/neilotoole/jsoncolor/issues).
For security vulnerabilities, follow [`SECURITY.md`](SECURITY.md) instead of
opening a public issue.

## Releases

Maintainers cut a release by pushing an annotated `vX.Y.Z` tag to `origin`. The
`## CHANGELOG` section in [`README.md`](README.md) is the human-readable
changelog. This project uses tags as the release mechanism and does not publish
GitHub Releases.
