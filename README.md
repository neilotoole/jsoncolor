[![Actions Status](https://github.com/neilotoole/jsoncolor/workflows/Go/badge.svg)](https://github.com/neilotoole/jsoncolor/actions?query=workflow%3AGo)
[![Go Report Card](https://goreportcard.com/badge/neilotoole/jsoncolor)](https://goreportcard.com/report/neilotoole/jsoncolor)
[![release](https://img.shields.io/github/v/release/neilotoole/jsoncolor)](https://github.com/neilotoole/jsoncolor/releases/latest)
[![Go Reference](https://pkg.go.dev/badge/github.com/neilotoole/jsoncolor.svg)](https://pkg.go.dev/github.com/neilotoole/jsoncolor)
[![license](https://img.shields.io/github/license/neilotoole/jsoncolor)](./LICENSE)

# `jsoncolor`

Package `neilotoole/jsoncolor` is a drop-in replacement for the standard library's
[`encoding/json`](https://pkg.go.dev/encoding/json) that emits colorized JSON, in the
style of [`jq`](https://jqlang.github.io/jq/).

Colorization and indentation are performed inline in the encoder, in a single pass over
the value, which makes indented output faster than indenting with `encoding/json` (see
[Benchmarks](#benchmarks)). Color is opt-in per `Encoder`, honors `NO_COLOR` and
`FORCE_COLOR`, and works on Windows via
[`mattn/go-colorable`](https://github.com/mattn/go-colorable).

From the example [`jc`](./cmd/jc/main.go) app:

![jsoncolor-output](./splash.png)

## Usage

Get the package per the normal mechanism (requires Go `1.27`+):

```shell
go get -u github.com/neilotoole/jsoncolor
```

Then:

```go
package main

import (
  "fmt"
  "github.com/mattn/go-colorable"
  json "github.com/neilotoole/jsoncolor"
  "os"
)

func main() {
  var enc *json.Encoder

  // IsColorTerminal reports false when stdout is not a terminal,
  // e.g. when piped or redirected, or in an IDE run console.
  if json.IsColorTerminal(os.Stdout) {
    // Safe to use color
    out := colorable.NewColorable(os.Stdout) // needed for Windows
    enc = json.NewEncoder(out)

    // DefaultColors are similar to jq
    clrs := json.DefaultColors()

    // Change some values, just for fun
    clrs.Bool = json.Color("\x1b[36m") // Change the bool color
    clrs.String = json.Color{}         // Disable the string color

    enc.SetColors(clrs)
  } else {
    // Can't use color; but the encoder will still work
    enc = json.NewEncoder(os.Stdout)
  }

  m := map[string]any{
    "a": 1,
    "b": true,
    "c": "hello",
  }

  if err := enc.Encode(m); err != nil {
    fmt.Fprintln(os.Stderr, err)
    os.Exit(1)
  }
}
```

## Configuration

To enable colorization, invoke [`enc.SetColors`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Encoder.SetColors).

The [`Colors`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Colors) struct
holds color config. The zero value and `nil` are both safe for use (resulting in no colorization).

The [`DefaultColors`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#DefaultColors) func
returns a `Colors` struct that produces results similar to `jq`:

```go
// DefaultColors returns the default Colors configuration.
// These colors largely follow jq's default colorization,
// with some deviation.
func DefaultColors() *Colors {
  return &Colors{
    Null:   Color("\x1b[2m"),
    Bool:   Color("\x1b[1m"),
    Number: Color("\x1b[36m"),
    String: Color("\x1b[32m"),
    Key:    Color("\x1b[34;1m"),
    Bytes:  Color("\x1b[2m"),
    Time:   Color("\x1b[32;2m"),
    Punc:   Color{}, // No colorization
    // The granular punctuation fields (Brackets, Braces, Comma,
    // Colon) are intentionally left as the zero value so that they
    // fall back to Punc, preserving the default (uncolored)
    // punctuation behavior.
    TextMarshaler: Color("\x1b[32m"), // Same as String
  }
}
```

As seen above, use the `Color` zero value (`Color{}`) to
disable colorization for that JSON element.

### Punctuation

[`Colors.Punc`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Colors) colors punctuation
(`[]{},:`). `Colors.Brackets`, `Colors.Braces`, `Colors.Comma` and `Colors.Colon`, when set,
override it for each class. The quotes around strings and keys take `Colors.String` and
`Colors.Key`.

### Color reset

Each colored token ends with `\x1b[0m`, which resets all text styling. So output
nested inside already-styled text, such as a colored diff line, clears that style. See
[#75](https://github.com/neilotoole/jsoncolor/issues/75).

### Detecting color support

[`IsColorTerminal`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#IsColorTerminal) reports
whether a writer is a color terminal. It honors `NO_COLOR`, `FORCE_COLOR` and `TERM=dumb`, and
returns false when output is piped or redirected; set `FORCE_COLOR` to colorize anyway, as in
`FORCE_COLOR=1 jc | less -R`. An IDE's run console isn't a terminal: in JetBrains IDEs, enable
*Emulate terminal in output console*. On Windows, `IsColorTerminal` enables virtual terminal
processing, and returns false on consoles that lack it; to color those anyway, set
`FORCE_COLOR` and wrap stdout with
[`colorable.NewColorable`](https://pkg.go.dev/github.com/mattn/go-colorable#NewColorable).

### Helper for `fatih/color`

It can be inconvenient to use terminal codes, e.g. `json.Color("\x1b[36m")`.
A helper package provides an adapter for [`fatih/color`](https://github.com/fatih/color).

```go
  // import "github.com/neilotoole/jsoncolor/helper/fatihcolor"
  // import "github.com/fatih/color"
  // import "github.com/mattn/go-colorable"
  
  out := colorable.NewColorable(os.Stdout) // needed for Windows
  enc = json.NewEncoder(out)
  
  fclrs := fatihcolor.DefaultColors()
  // Change some values, just for fun
  fclrs.Number = color.New(color.FgBlue)
  fclrs.String = color.New(color.FgCyan)
  
  clrs := fatihcolor.ToCoreColors(fclrs)
  enc.SetColors(clrs)
```

## Relationship to `encoding/json`

`jsoncolor` is a drop-in for [`encoding/json`](https://pkg.go.dev/encoding/json). Alias the
import:

```go
  import json "github.com/neilotoole/jsoncolor"
```

It tracks Go `1.27`'s `encoding/json`, and matches its output, decoding and errors apart from
rare edge cases. Built with `GOEXPERIMENT=nojsonv2`, `jsoncolor` keeps the default behavior,
except where the standard library's own types, and its `Compact` and `Indent`, which
`jsoncolor` calls, differ in that mode, and in a few error messages. The differences worth
knowing:

- [`Marshal`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Marshal) and
  [`MarshalIndent`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#MarshalIndent) are
  uncolored. Color comes from
  [`Encoder.SetColors`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Encoder.SetColors),
  or [`Append`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Append) with a `*Colors`.
- An `Encoder` can turn off map key sorting, and skip validating a `RawMessage`, with
  [`SetSortMapKeys`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Encoder.SetSortMapKeys)
  and
  [`SetTrustRawMessage`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Encoder.SetTrustRawMessage).
- On malformed input, `Unmarshal` can leave the target partly or wholly decoded, where
  `encoding/json` checks the whole input first and leaves it untouched. A `Decoder` checks each
  value before decoding it, as `encoding/json` does.
- A `Decoder` drops long runs of whitespace while it looks for the next value or token, rather
  than buffering them ([#144](https://github.com/neilotoole/jsoncolor/issues/144)).

## Example app: `jc`

See [`cmd/jc`](cmd/jc/main.go) for a trivial CLI implementation that can accept JSON input,
and output that JSON in color.

```shell
# From project root
$ go install ./cmd/jc
$ cat ./testdata/sakila_actor.json | jc
```

## Benchmarks

[`BenchmarkEncode`](./bench_test.go) encodes 10,000 rows of mixed values. Compared with Go
`1.27`'s `encoding/json`:

| Encoder                                            | Single-line | Indented | Allocations      |
|----------------------------------------------------|------------:|---------:|-----------------:|
| `jsoncolor`, no color                              |        −68% |     −70% |             −95% |
| `jsoncolor`, colored                               |        −64% |     −67% |             −95% |
| `segmentio/encoding` `v0.5.4` (upstream, no color) |        −70% |     −59% |             −95% |
| `nwidger/jsoncolor` `v0.3.2`                       |       +380% |    +377% | +815% to +1,030% |

Each figure is the change against `encoding/json`, in time or in allocations; negative is
better.

`jsoncolor` indents inline, in one pass, where `encoding/json` indents in a second pass. Go
`1.27`'s [`encoding/json/v2`](https://pkg.go.dev/encoding/json/v2) performs much better than
`encoding/json` and isn't in this comparison; a future `jsoncolor/v2` package will compete with
it, but isn't available yet.

Measured on an Apple M1 Max with Go `1.27.4` and `jsoncolor` `v0.11.0`, as the mean of ten 1s
runs. This is one synthetic document; benchmark your own workload. `BenchmarkCmp` compares
`jsoncolor` with the [`segmentio/encoding`](https://github.com/segmentio/encoding) upstream it
is forked from, per value shape.

## Contributing

Contributions are welcome! See [`CONTRIBUTING.md`](CONTRIBUTING.md) for how to build,
test, and submit changes, and please follow the [Code of Conduct](CODE_OF_CONDUCT.md).
To report a security vulnerability, see [`SECURITY.md`](SECURITY.md).

## CHANGELOG

See [`CHANGELOG.md`](CHANGELOG.md), especially before upgrading: it marks each breaking change
with ☢️.

### Go versions

Each `jsoncolor` release needs a minimum Go version. Find the Go version your module builds with
to see which `jsoncolor` to use.

| Your Go version  | Use `jsoncolor`    | Support status      | Why?                                                                           |
|------------------|--------------------|---------------------|--------------------------------------------------------------------------------|
| `1.27` or later  | `v0.11.0` or later | Supported           | The current line, which tracks Go `1.27`'s `encoding/json`.                    |
| `1.25` or `1.26` | `v0.10.x`          | Security fixes only | The last line for Go `1.25` and `1.26`, and the Go team still supports `1.26`. |
| `1.17` to `1.24` | `v0.7.2`           | Unsupported         | The Go team no longer supports these Go versions.                              |
| `1.16`           | `v0.6.0`           | Unsupported         | The Go team no longer supports this Go version.                                |

`v0.11.0` tracks Go `1.27`'s `encoding/json`, so it requires Go `1.27`. The `v0.10` line is the
last for Go `1.25` and `1.26`. To use it, run `go get github.com/neilotoole/jsoncolor@v0.10`,
which selects the latest `v0.10.x` release.

## Acknowledgments

- [`jq`](https://jqlang.github.io/jq/): sine qua non.
- [Go](https://go.dev): the `golang_*_test.go` files are ported from the standard library's `encoding/json` tests, `syntax.go` adapts its syntax error reporting, `stringopt.go` adapts json/v2's string unquoting, and `codec.go` and `tag.go` adapt json/v2's struct field resolution, tag parsing and name folding. That code is under Go's BSD-style license, in [`LICENSE-GO`](LICENSE-GO).
- [`segmentio/encoding`](https://github.com/segmentio/encoding): `jsoncolor` is layered into Segment's JSON encoder. They did the hard work. Much gratitude to that team.
- [`sq`](https://github.com/neilotoole/sq): `jsoncolor` is effectively an extract of code created specifically for `sq`.
- [`mattn/go-colorable`](https://github.com/mattn/go-colorable): no project is complete without `mattn` having played a role.
- [`fatih/color`](https://github.com/fatih/color): the color library.
- Special shout out to [`@hermannm`](https://github.com/hermannm) for all his help over the years.

### Related

- [`nwidger/jsoncolor`](https://github.com/nwidger/jsoncolor)
- [`hokaccha/go-prettyjson`](https://github.com/hokaccha/go-prettyjson)
- [`TylerBrock/colorjson`](https://github.com/TylerBrock/colorjson)

## License

[MIT](LICENSE) © Neil O'Toole. Code adapted from Go is under Go's
[BSD-style license](LICENSE-GO).
