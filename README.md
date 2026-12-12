[![Actions Status](https://github.com/neilotoole/jsoncolor/workflows/Go/badge.svg)](https://github.com/neilotoole/jsoncolor/actions?query=workflow%3AGo)
[![Go Report Card](https://goreportcard.com/badge/neilotoole/jsoncolor)](https://goreportcard.com/report/neilotoole/jsoncolor)
[![release](https://img.shields.io/badge/release-v0.10.2-green.svg)](https://github.com/neilotoole/jsoncolor#v0102)
[![Go Reference](https://pkg.go.dev/badge/github.com/neilotoole/jsoncolor.svg)](https://pkg.go.dev/github.com/neilotoole/jsoncolor)
[![license](https://img.shields.io/github/license/neilotoole/jsoncolor)](./LICENSE)

# jsoncolor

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

Get the package per the normal mechanism (requires Go 1.27+):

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

[`Colors.Punc`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Colors) is the
fallback color for punctuation (`[]{},:`). The individual classes can also be set via
`Colors.Brackets`, `Colors.Braces`, `Colors.Comma`, and `Colors.Colon`, each falling back
to `Colors.Punc` when unset. The structural `"` around strings and keys is colored by
`Colors.String` and `Colors.Key`, not `Colors.Punc`.

### Color reset

`Color` is the prefix only. The encoder closes every colorized token with the
fixed sequence `\x1b[0m` (SGR 0), and there is no way for a caller to supply a
different closer.

`\x1b[0m` resets *every* terminal attribute, not just the ones the prefix set.
That is the safe default: no attribute can leak out of a token. The trade-off is
composability. jsoncolor output is not safe to nest inside a region that is
already styled, because the first colorized token clears that styling for the
remainder of the output. Rendering colorized JSON inside a diff line that has a
background color, inside a TUI panel with an inherited style, or after a styled
log prefix will each drop the surrounding style.

An attribute-specific closer (`\x1b[39m` for "default foreground", `\x1b[22m`
for "normal intensity", and so on) would leave untouched attributes alone, but
jsoncolor cannot compute one. `Color` arrives as already-rendered opaque bytes,
so given `\x1b[34;1m` the encoder has no way to know that those parameters mean
blue and bold. See [#75](https://github.com/neilotoole/jsoncolor/issues/75) for
the full analysis, including the API options if this is ever addressed.

### Detecting color support

[`IsColorTerminal`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#IsColorTerminal)
reports whether a writer is a terminal that can display color. It checks `NO_COLOR`, then
`FORCE_COLOR`, then `TERM=dumb`, and finally whether the writer is a terminal. It returns
false whenever output is piped or redirected, which is the desired behavior: escape codes
should not end up in a file or in a downstream program. Set `FORCE_COLOR` to colorize
anyway, e.g. when piping to a pager that renders escape codes (`jc | less -R`).

`IsColorTerminal` likewise returns false in an IDE's run-configuration console, which is not
a terminal at all: it does not set `TERM`, and is a pipe rather than a TTY. In JetBrains IDEs,
ticking *Emulate terminal in output console* in the run configuration gives the process a real
terminal, and color then works. An IDE's embedded terminal, such as GoLand's Terminal tool
window, is already a real terminal and needs nothing.

On Windows, `IsColorTerminal` also enables virtual terminal processing on the console. The
usage example additionally wraps stdout with
[`colorable.NewColorable`](https://pkg.go.dev/github.com/mattn/go-colorable#NewColorable),
which translates escape codes for Windows consoles that do not process them natively.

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

This package is a full drop-in for [`encoding/json`](https://pkg.go.dev/encoding/json),
a property inherited from the ancestral
[`segmentio/encoding/json`](https://pkg.go.dev/github.com/segmentio/encoding/json) package.
To drop in, alias the import:

```go
  import json "github.com/neilotoole/jsoncolor"
```

A few things are worth knowing:

- [`Marshal`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Marshal) and
  [`MarshalIndent`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#MarshalIndent) are
  uncolored. Color reaches the encoder only through
  [`Encoder.SetColors`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Encoder.SetColors),
  or by calling the low-level
  [`Append`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Append) with a `*Colors`.
- `MarshalIndent` indents inline, in the same single pass as
  [`Encoder.SetIndent`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Encoder.SetIndent),
  rather than re-scanning compact output as `encoding/json` does. `Append` gets the same when
  passed an [`Indenter`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Indenter),
  constructed with [`NewIndenter`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#NewIndenter).
  One subtlety, inherited from `encoding/json`: `MarshalIndent(v, "", "")` still breaks
  lines, whereas `Encoder.SetIndent("", "")` disables indentation.
- [`Encoder.SetSortMapKeys`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Encoder.SetSortMapKeys)
  toggles map key sorting, which `encoding/json` always performs and which is on by default
  here too.
  [`Encoder.SetTrustRawMessage`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Encoder.SetTrustRawMessage)
  skips validation of `RawMessage` values known to be valid JSON, e.g. because they came
  from `Unmarshal`. Both are inherited from `segmentio/encoding`.
- `time.Duration` encodes and decodes as its `int64` nanosecond count, matching `encoding/json`.
  `segmentio/encoding` encodes it as a string (`"3s"`) and decodes one too; this package does
  neither.
- A [`Decoder`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Decoder) drops the
  whitespace before a value or token, with any comma or colon in it, when they fill the 32 KiB
  read buffer and more must be read; if the comma or colon and the whitespace after it don't
  fill it, only the whitespace before the comma or colon is dropped. It counts what it drops in
  [`InputOffset`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Decoder.InputOffset).
  `encoding/json` buffers all of it until the next value or token: 64 MiB of spaces between
  two values, or after a comma in an array read with
  [`Token`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Decoder.Token), allocates
  256 MiB there, which matters for a stream that sends whitespace as a keep-alive
  ([#144](https://github.com/neilotoole/jsoncolor/issues/144)). Dropping a run moves where
  the `Decoder`'s reads end, so, as at any read boundary, a syntax error may name a multi-byte
  character or an escape sequence only as far as it was read, with the `Offset` to match (see
  [#116](https://github.com/neilotoole/jsoncolor/issues/116) under CHANGELOG). Otherwise, only
  `Buffered` differs: after a run that's dropped, if `Decode` or `Token` returns an error, `io.EOF` included,
  without reading a value or token, or `More` is called,
  [`Buffered`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Decoder.Buffered) starts
  part-way through it, or after it, where `encoding/json`'s starts at its beginning
  ([#109](https://github.com/neilotoole/jsoncolor/issues/109)). A comma or colon dropped with
  the run, which is still to be read, comes first, and `Buffered` then returns an `io.Reader`
  that isn't a `*bytes.Reader`, as `encoding/json`'s always is.
- [`Unmarshal`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Unmarshal) decodes in
  one pass, checking the syntax as it goes, as json/v2's own `Unmarshal` does. On input with a
  syntax error, or nested more than 10,000 levels deep, it returns a `*SyntaxError`, as
  `encoding/json` does, but what precedes the error stays decoded, where `encoding/json` checks the whole input first and leaves the
  target as it was. Neither documents what the target holds after an error, and checking first
  would add about half again to the time to decode into a struct, on every call. An
  `interface{}` keeps its value, as in both.
  [`Decoder.Decode`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Decoder.Decode)
  reads a whole value before decoding it, so it leaves the target as it was, as
  `encoding/json` does ([#129](https://github.com/neilotoole/jsoncolor/issues/129)).
- An `UnmarshalJSON` method, or an `UnmarshalText` method for a string of printable ASCII
  without escape sequences, gets a slice of the input, as in `encoding/json`, and so may change it.
  Because jsoncolor checks the input's syntax after decoding fails (a `Decoder` checks it
  again then), after a method changed the input it may report a `*SyntaxError` about the
  changed bytes in place of `encoding/json`'s error: the method's own, a later value's, or
  a syntax error later in the input, since `encoding/json` checks the input first. That
  doesn't arise in a decode into a type that may hold a value with json/v2's
  `UnmarshalJSONFrom` method, including one the method declines: there the two methods get
  a copy of their bytes, which the method's decoder of the document reads ([#139](https://github.com/neilotoole/jsoncolor/issues/139)). `encoding/json`'s documentation of
  the two methods doesn't forbid changing the bytes, though json/v2's does for
  `UnmarshalJSON`, and a method that leaves them as they are gets the same error from both.
  Of the two fixes, copying the bytes for each call made `BenchmarkUnmarshalMethods` 17–69%
  slower, and checking the input first would add a scan that takes about 40% of the time
  to decode `BenchmarkCodeUnmarshal`'s corpus
  ([#152](https://github.com/neilotoole/jsoncolor/issues/152)). An `UnmarshalJSONFrom`
  method that doesn't decline reads a copy of its value, since it may compact or format
  the value it reads in place with `jsontext.Value`'s methods.
- Encoding a map with `SortMapKeys` (the default for `Marshal` and an `Encoder`) reads its
  values before calling any of their methods, so that the map costs a few allocations
  rather than one per entry ([#100](https://github.com/neilotoole/jsoncolor/issues/100)). A
  method that changes the map it's in while the map is encoded, such as a value's
  `MarshalJSON` setting another entry, isn't reflected in the output, where
  `encoding/json`, which reads each value as it writes it, writes the changed value. One
  that deletes an entry no longer panics, as it does in `encoding/json`: the entry is
  written as it was. Without `SortMapKeys`, entries are read as the map is iterated, so such
  a change may or may not be reflected, as in a `range` over the map.
- jsoncolor follows Go 1.27's default `encoding/json`, which is backed by json/v2. Built
  with `GOEXPERIMENT=nojsonv2`, where `encoding/json` reverts to its older implementation,
  jsoncolor keeps the default behavior rather than the older one: for example, it still
  encodes with `AppendText`, applies Go 1.27's `omitzero` rules, and returns the same
  errors, including the `*SyntaxError` for invalid `MarshalJSON` output or `RawMessage`
  ([#98](https://github.com/neilotoole/jsoncolor/issues/98)). What jsoncolor can't keep
  is what the standard library's own types do differently in that mode:
  - json/v2's `MarshalJSONTo` and `UnmarshalJSONFrom` methods don't exist, so no type has
    them. That includes `json.Number`, which has them by default: a struct that embeds
    `json.Number` is encoded as that number by default and as an object without the
    experiment, and the keys of a `map[json.Number]` that hold invalid UTF-8 can sort
    differently.
  - `json.RawMessage` is an alias of `jsontext.Value` by default, so an error about one
    names `*jsontext.Value` by default and `*json.RawMessage` without the experiment.
  - There's no `jsontext` to read a `RawMessage` catch-all field with, so if it holds
    invalid JSON, the `*UnsupportedValueError` has jsoncolor's own message, such as
    `invalid character '}' looking for beginning of object key string` for `{"a":1,}`
    ([#141](https://github.com/neilotoole/jsoncolor/issues/141)). Members nested too deep
    only below the struct fail with an `*UnsupportedValueError` too, `exceeded max depth`,
    rather than a `*SyntaxError`.
  - `Compact`, `HTMLEscape` and `Indent` call `encoding/json`'s, and so behave as it does.
  - `json.UnmarshalTypeError`'s message is the older implementation's, though the fields the
    two share are the same: where the last part of the field it names is all digits, as an
    array or slice index is, or a map key or field name may be, Go 1.27 leaves out "Go
    struct field", and the older implementation doesn't. Decoding `[1e999]` into an `any`
    gives `json: cannot unmarshal number 1e999 into .0 of type float64` by default, and
    `... into Go struct field .0 of type float64` without the experiment.
  - `json.UnmarshalTypeError` has no `Err` field. Where Go 1.27 puts the reason for an
    error there, such as for a struct with a `format` tag option, jsoncolor returns the
    `*UnmarshalTypeError` wrapped in an error whose message adds the reason; `errors.As`
    still finds it.

## Example app: `jc`

See [`cmd/jc`](cmd/jc/main.go) for a trivial CLI implementation that can accept JSON input,
and output that JSON in color.

```shell
# From project root
$ go install ./cmd/jc
$ cat ./testdata/sakila_actor.json | jc
```

## Benchmarks

[`benchmark_test.go:BenchmarkEncode`](./benchmark_test.go) encodes 10,000 rows of mixed
scalar values, each also carrying the decoded `testdata/sakila_actor.json` document, with
four encoders:

- Stdlib [`encoding/json`](https://pkg.go.dev/encoding/json).
- [`segmentio/encoding`](https://github.com/segmentio/encoding) `v0.5.4`, the upstream this
  package is forked from (as `segmentj`).
- `neilotoole/jsoncolor` (this package) `v0.10.0`, with and without color.
- [`nwidger/jsoncolor`](https://github.com/nwidger/jsoncolor) `v0.3.2`.

Two other Go JSON colorization packages,
[`hokaccha/go-prettyjson`](https://github.com/hokaccha/go-prettyjson) and
[`TylerBrock/colorjson`](https://github.com/TylerBrock/colorjson), are excluded because
they do not provide a stdlib-compatible `Encoder`.

Apple M1 Max, Go 1.26.5, `-benchtime=2s -count=10`, summarized by
[`benchstat`](https://pkg.go.dev/golang.org/x/perf/cmd/benchstat). Rows are named by
sub-benchmark, without the `Encode/` prefix and `-10` GOMAXPROCS suffix. Variation across the
ten runs was within 2% on every row and is omitted. `vs stdlib` is the change in `sec/op`
relative to the `encoding/json` row with the same indentation setting; negative is faster.

| Benchmark | sec/op | vs stdlib | B/op | allocs/op |
|---|---:|---:|---:|---:|
| `stdlib_NoIndent` | 9.663m | — | 6.061Mi | 70.02k |
| `stdlib_Indent` | 16.53m | — | 8.058Mi | 70.03k |
| `segmentj_NoIndent` | 4.991m | −48.3% | 4.232Mi | 10.02k |
| `segmentj_Indent` | 11.39m | −31.1% | 3.226Mi | 10.02k |
| `neilotoole_NoIndent_NoColor` | 5.245m | −45.7% | 4.232Mi | 10.02k |
| `neilotoole_Indent_NoColor` | 6.066m | −63.3% | 6.225Mi | 10.02k |
| `neilotoole_NoIndent_Color` | 5.921m | −38.7% | 8.232Mi | 10.03k |
| `neilotoole_Indent_Color` | 6.932m | −58.1% | 10.23Mi | 10.03k |
| `nwidger_NoIndent_NoColor` | 102.5m | +960.7% | 55.08Mi | 2.270M |
| `nwidger_Indent_NoColor` | 123.7m | +648.3% | 59.96Mi | 2.700M |
| `nwidger_NoIndent_Color` | 103.8m | +974.2% | 55.08Mi | 2.270M |
| `nwidger_Indent_Color` | 123.7m | +648.3% | 59.96Mi | 2.700M |

What these particular results say:

- Indentation is where the inline approach pays off. jsoncolor's indented output is 2.7×
  faster than `encoding/json`'s and 1.9× faster than the segmentio upstream's, both of which
  indent in a second pass. Indenting adds 16% to jsoncolor's compact time, against 71% for
  `encoding/json` and 128% for segmentio.
- Compact, uncolored output runs about 5% behind the segmentio upstream, which is the cost of
  the color-capable walk. It is still 1.8× faster than `encoding/json`, with a seventh of the
  allocations.
- Color adds 13–14% and about ten allocations.
- `nwidger/jsoncolor` is roughly 20× slower, with over 200× the allocations.

This is one synthetic document; benchmark your own workload. For a per-shape comparison
against the segmentio upstream, see `BenchmarkCmp` and the table in the
[v0.10.0](#v0100) changelog entry.

## Contributing

Contributions are welcome! See [`CONTRIBUTING.md`](CONTRIBUTING.md) for how to build,
test, and submit changes, and please follow the [Code of Conduct](CODE_OF_CONDUCT.md).
To report a security vulnerability, see [`SECURITY.md`](SECURITY.md).

<a name="history"></a>
## CHANGELOG

History: this package started as an extract of [`sq`](https://github.com/neilotoole/sq)'s JSON
encoding package, which itself was a fork of the
[`segmentio/encoding`](https://github.com/segmentio/encoding) JSON encoding package. Note that the
original `sq` JSON encoder was forked from Segment's codebase at `v0.1.14`, so
the codebases have diverged significantly by now.

### [Unreleased](https://github.com/neilotoole/jsoncolor/compare/v0.10.1...HEAD)

#### Added

- [#135](https://github.com/neilotoole/jsoncolor/issues/135): [`Decoder.Token`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Decoder.Token) and [`Decoder.More`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Decoder.More), which `encoding/json` has had since Go 1.5, so that code that reads a stream token by token, such as a large array element by element, builds with jsoncolor and behaves as with Go 1.27's `encoding/json`. A token is a `Delim` for `[ ] { }`, a `bool`, a `float64` (a `Number` with `UseNumber`), a `string`, or `nil`; commas and colons are checked, and not returned. `Token`, `More` and `Decode` can be mixed on one `Decoder`: `Decode` reads the next value wherever the tokens have got to. The errors and their offsets, and `InputOffset`, are `encoding/json`'s: `Token` returns `io.EOF` when the input ends after a whole token, even within an array or object, and doesn't keep its errors, where `Decode` and `More` keep an error from reading the stream, which every later `Decode` and `Token` returns; an error from decoding a value that has been read into its target isn't kept. A syntax error at a multi-byte character or an escape sequence that the two have read different amounts of may differ ([#116](https://github.com/neilotoole/jsoncolor/issues/116); see [Relationship to `encoding/json`](#relationship-to-encodingjson)). `Buffered` starts where `encoding/json`'s does, except after whitespace that a `Decoder` drops to bound its memory ([#109](https://github.com/neilotoole/jsoncolor/issues/109), [#144](https://github.com/neilotoole/jsoncolor/issues/144); see [Relationship to `encoding/json`](#relationship-to-encodingjson)); a comma or colon dropped with it then comes first, and `Buffered` returns an `io.Reader` that isn't a `*bytes.Reader`.
- [#103](https://github.com/neilotoole/jsoncolor/issues/103): json/v2's `embed` struct tag option. A field tagged `embed` with no name, of a struct type or an unnamed pointer to one, has its fields inlined as if it were a Go embedded field, in encoding and decoding, as in Go 1.27's `encoding/json`: `N Inner` tagged `json:",embed"` writes Inner's fields, not `"N":{…}`. Its other options are ignored, and a nil pointer adds nothing. A field so tagged that is a map with string keys, or a `RawMessage`, is the struct's catch-all: its members are written after the struct's other fields (map keys sorted, with `SortMapKeys`, and a `RawMessage`'s members compacted), and members that match no field are decoded into it, even with `DisallowUnknownFields`. A `RawMessage` catch-all must be empty or a JSON object, also with `TrustRawMessage`. If it isn't, or it's invalid JSON, encoding fails with the `*UnsupportedValueError` `encoding/json` returns, `Value` unset: `embedded raw value must be a JSON object` if its first token is valid but doesn't open an object (`[1,}`), `unexpected EOF` if it's only whitespace, and otherwise `jsontext`'s message, with the JSON pointer and offset of the error within the field where it gives them, such as `jsontext: invalid character ',' at start of value after offset 6` for `{"a":1,}` ([#141](https://github.com/neilotoole/jsoncolor/issues/141)). Members nested too deep only below the struct fail with `encoding/json`'s `*SyntaxError` for that. Only the least deep catch-all field is used, and none if two are equally deep. Two Go 1.27.5 panics are errors instead: decoding into a `RawMessage` catch-all whose content doesn't end with `}`, and into a catch-all reached through a nil pointer to an unexported embedded struct.
- [#88](https://github.com/neilotoole/jsoncolor/issues/88): The `omitzero` struct tag option, as in `encoding/json` since Go 1.24. A field tagged `omitzero` is omitted when its type's `IsZero() bool` method reports true (value or pointer receiver). A nil pointer of such a type counts as zero without calling the method, as does an interface whose type includes `IsZero` when it is nil or holds a nil pointer. If the type has no such method, the field is omitted when it holds the zero value of its type, so an `any` holding a nil pointer is written, as `null`. With both `omitempty` and `omitzero`, the field is omitted if either applies. A pointer-receiver `IsZero` on a field that isn't addressable runs on a copy of the value, which is then encoded, as in Go 1.27. These rules, and the unexported embedded field rule below, follow Go 1.27's default `encoding/json` (backed by json/v2) also when built with `GOEXPERIMENT=nojsonv2`, where the older `encoding/json` differs in some cases ([#98](https://github.com/neilotoole/jsoncolor/issues/98)). Previously `omitzero` was ignored and the field always written.
- [#90](https://github.com/neilotoole/jsoncolor/issues/90): Values implementing [`encoding.TextAppender`](https://pkg.go.dev/encoding#TextAppender) are encoded with their `AppendText` method, as in `encoding/json` from Go 1.27: as a JSON string, colored like `MarshalText` output, and as map keys.
- [#90](https://github.com/neilotoole/jsoncolor/issues/90): Values implementing json/v2's [`MarshalerTo`](https://pkg.go.dev/encoding/json/v2#MarshalerTo) are encoded with their `MarshalJSONTo` method, which Go 1.27's `encoding/json` prefers to every other method. The standard library calls the method, with the encoder's HTML-escaping option; jsoncolor then colors and indents its output. The method runs as a standalone value, so position-dependent encoder state such as `StackPointer` is that of a top-level value ([#90](https://github.com/neilotoole/jsoncolor/issues/90)). Without the default `jsonv2` experiment (`GOEXPERIMENT=nojsonv2`), the method is ignored, as `encoding/json` ignores it.
- [#90](https://github.com/neilotoole/jsoncolor/issues/90): Values implementing json/v2's [`UnmarshalerFrom`](https://pkg.go.dev/encoding/json/v2#UnmarshalerFrom) are decoded with their `UnmarshalJSONFrom` method, which Go 1.27's `encoding/json` prefers to `UnmarshalJSON` and `UnmarshalText`, also on a struct field with the `,string` option and on the elements of a byte slice decoded from a JSON array. The method is called as `encoding/json` calls it: its decoder has the options `encoding/json` gives it, including the decoder's `UseNumber` and `DisallowUnknownFields` and, on a field, the `,string` option; a method that declines with `errors.ErrUnsupported`, reading nothing, leaves the value to be decoded as it would be without the method, by jsoncolor, with its flags; a method that doesn't read exactly one value, or declines after reading, fails with json/v2's error for that; and the method's own error is returned as `encoding/json` returns it: as it is ([#125](https://github.com/neilotoole/jsoncolor/issues/125)), but converted from json/v2's errors, and with `io.EOF` reported as unexpected end of input. A map key is never decoded with the method, and a `null` sets a pointer to nil without calling it, as in `encoding/json`. The method reads the document's own decoder, at its value, as in `encoding/json`, so position-dependent decoder state such as `InputOffset` and `StackPointer` is that in the document, as are the path and offset in an `*UnmarshalTypeError` the method gets from decoding with json/v2 on it (`X.N` for the method's value in field `X`; [#139](https://github.com/neilotoole/jsoncolor/issues/139)), and a method that reads past its value reads what follows it. The exceptions are a field with the `,string` option, and a value decoded through an interface that holds a pointer to it, if the type decoded into doesn't otherwise hold a value with the method: there the method reads a decoder of its value alone, whose state is that of a top-level value. Without the `jsonv2` experiment, the method is ignored, as `encoding/json` ignores it. Previously the method was ignored with the experiment too.
- [#90](https://github.com/neilotoole/jsoncolor/issues/90): Map keys of every type that Go 1.27's `encoding/json` accepts. A pointer key is followed: a nil pointer is written as `""` when its type has `AppendText` or `MarshalText`, and is otherwise an error. Floating-point keys are written as quoted JSON numbers (`"1.5"`, `"1e+21"`). Keys of interface type, including `any`, are written as the value they hold: a string, a number (except a `float64` held by exactly an `any`, which `encoding/json` rejects; another empty interface type quotes it), or a value with a text method. Pointer-shaped key types, such as a struct with a single pointer field, are supported too. Previously each of these key types made the whole map an `*UnsupportedTypeError`, and a pointer key with `MarshalText` could crash the process.

#### Changed

- [#162](https://github.com/neilotoole/jsoncolor/issues/162): Encoding an addressable value with json/v2's `MarshalJSONTo` method, such as a field of a struct encoded through a pointer, or a slice element, allocates nothing of jsoncolor's own, where it allocated four times, and one that isn't addressable allocates twice rather than four times: the standard library writes the method's output through pooled `encoding/json` `Encoder`s, each with its own buffer and its options set once, rather than a new `Encoder` for each value, and a value-receiver method's value, where it is addressable, is passed to it by pointer, rather than copied. A slice of such values encodes in about a third less time.
- [#99](https://github.com/neilotoole/jsoncolor/issues/99): Encoding a value with a value-receiver `MarshalJSON` or `MarshalText` method, such as a UUID, decimal or enum type, or a `RawMessage`, allocates nothing of its own, also with `TrustRawMessage`, where it allocated once or twice for each, as `encoding/json` doesn't. One with a value-receiver `AppendText` method allocates once less, for the buffer the method appends to. The method is called through a pointer to the value, rather than on a copy boxed in an interface; `MarshalJSON` output and `RawMessage`s are read with pooled `Tokenizer`s, rather than one on the heap for each; and a `RawMessage` is no longer boxed for an error that doesn't happen. A struct of four such fields encodes in about a third less time, and a large value with a value-receiver method is copied once less per encode.
- [#100](https://github.com/neilotoole/jsoncolor/issues/100): Encoding a map outside the encoder's fast paths, such as a `map[string]int`, `map[int]int` or `map[string]*T`, allocates a few times per map rather than about twice per entry: its entries are read into memory made once for the map, rather than each key and value copied by `reflect`. For 64 entries, 2 allocations unsorted and 7 sorted, where there were 65–132, in up to 30% less time, and no more at worst. Unsorted, the entries are read one at a time into one key and one value, which are reused, and a key's name, from `MarshalText` or `AppendText`, is computed as the key is written, rather than all of them first: if one key's method fails and another entry's value fails too, either error may be reported, as the entries come in the map's order. Sorted, the values are read before any method is called, so a method that changes the map while it's encoded isn't reflected (see [Relationship to `encoding/json`](#relationship-to-encodingjson)). A map whose keys have text methods takes about half the allocations it did, and 16–18% less time.
- [#135](https://github.com/neilotoole/jsoncolor/issues/135): A [`Decoder`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Decoder) reads on after its reader returns `io.EOF`, as Go 1.27's does: `io.EOF` ends only the call that reads it, or a number at the end of the input read so far, and the next call reads again. So a reader such as a terminal's, which returns `io.EOF` at Ctrl-D and then more input, is read to its end: `1`, then `io.EOF`, then ` 2` decodes as `1` and then `2`, where jsoncolor stopped after `1`, and `{"a":1`, then `io.EOF`, then `}` decodes as `{"a":1}`, where jsoncolor returned `io.ErrUnexpectedEOF`. Once `Decode` has returned `io.EOF`, or another error from reading the input, it returns it on every later call, as before.
- [#116](https://github.com/neilotoole/jsoncolor/issues/116): A `*SyntaxError` from `Unmarshal`, `Parse` or `Decoder.Decode` has the message and `Offset` Go 1.27's `encoding/json` gives it: `invalid character 'x' after array element` at offset 4 for `[1 x`, where jsoncolor gave `json: expected ',' after array element but found 'x': x` at offset 0. The message no longer starts with `json: ` or ends with the rest of the input, and its wording is no longer sometimes wrong, as "object field" was for an array. `Offset` is the number of bytes read before the error, in the stream for a `Decoder`. As in `encoding/json`, which checks the input before decoding it, `Unmarshal` reports the first syntax error in the whole input, input after the value included, over an error from decoding; `Parse` checks the value it decodes, and leaves what follows it as the rest. The input is scanned again for the error only when decoding fails or input follows the value, once, so decoding valid input costs nothing more. `io.EOF` from a value's decoding method, which is reported as `unexpected end of JSON input`, has the end of the input as its `Offset`: of the whole input for `Unmarshal`, and of the value for a `Decoder`, as in `encoding/json`, and for `Parse`. A `Decoder`'s message names the input read so far, as `encoding/json`'s does, so a multi-byte character or a `\u` escape that the end of a read cuts short is named as far as it goes; the two agree but where their reads end differently. A catch-all `RawMessage` field (`json:",embed"`) that holds invalid JSON fails to encode with `encoding/json`'s error (see [#103](https://github.com/neilotoole/jsoncolor/issues/103) above), but with jsoncolor's own message with `GOEXPERIMENT=nojsonv2` ([#141](https://github.com/neilotoole/jsoncolor/issues/141)).
- [#128](https://github.com/neilotoole/jsoncolor/issues/128): An `*UnmarshalTypeError` from decoding has the contents Go 1.27's `encoding/json` gives it, and so the same message. `Value` is the kind of JSON value (`string`, `number`, `bool`, `array`, `object`), with the number for one a numeric type can't hold (`number 1.5`, `number 1e1000`), where jsoncolor gave a quoted prefix of the rest of the input. `Field` is the path from the top of the input to the value, as in a JSON pointer with dots for its slashes: member names as they are in the input, map keys, and array indices (`Ts.2.Y`, with `~1` for a `/` and `~0` for a `~` in a name), without the trailing dot it had. `Struct` is the name of the type decoded into, after one pointer, if the path isn't empty, where jsoncolor joined the types of every object and array on the way. `Offset` is the offset past the value in the input, or past the `{` or `[` that opens an object or array, where it was 0; through a `Decoder`, it is within the value decoded, as in `encoding/json`. `Type` is the type decoded into, such as a named `type N int64`, where it was the kind's own type (`int64`). A JSON value that isn't a string, for a type decoded with `UnmarshalText`, names the type rather than a pointer to it, with the reason "JSON value must be string type". A `json.Number`'s errors have no path or offset, and an interface with methods has the offset of its value, both as in `encoding/json`. A map key is no longer formatted for an error's path, which called its `String` method. An error from a value's own decoding method is still returned as it is ([#125](https://github.com/neilotoole/jsoncolor/issues/125)), with the path and offset it has: one an `UnmarshalJSONFrom` method gets from decoding with json/v2 on its decoder has them in the document, as in `encoding/json` ([#139](https://github.com/neilotoole/jsoncolor/issues/139)).
- [#129](https://github.com/neilotoole/jsoncolor/issues/129): Decoding goes on after an error that doesn't stop it, as in Go 1.27's `encoding/json`, and returns the first such error once the rest of the value is decoded. Previously jsoncolor stopped at the first error, so what followed it was left undecoded. Such errors are a value of the wrong type or a number that doesn't fit (an `*UnmarshalTypeError`), an unknown field with `DisallowUnknownFields`, and an error from a value's `UnmarshalJSON`, `UnmarshalText` or `UnmarshalJSONFrom` method. A value that fails is left as it was, or as far as its decoding got: an element of a slice or array keeps what was there, a map's value is set, and an `interface{}` that a number doesn't fit is set to `float64(0)`. A map key that fails is skipped, with its value, and the map is made all the same. A syntax error, input nested too deeply, and an object for a struct with json/v2's `format` option still stop the decoding. A syntax error and input nested too deeply are reported first; the `format` option's error is reported only if there's no error before it, as in `encoding/json`. As an element of a slice or array, or a value of a map, such a struct stops the decoding too, where `encoding/json` (Go 1.27.5) goes on reading the object's members as if they were the enclosing container's, and adds stray elements or keys for them. A method's error stops the decoding too where `encoding/json` stops for it: a `*jsontext.SyntacticError`, reported as a `*SyntaxError`, and a `jsontext.Decoder`'s error for one from its reader, reported as that error; either is reported over an error before it. When the decoding stops, a slice keeps the element that failed, a map the entry, and a map is made before its first member, as in `encoding/json`. `io.EOF` itself from `UnmarshalJSON` or `UnmarshalText` is the `*SyntaxError` for input that ends early, as in `encoding/json` and as it was already from `UnmarshalJSONFrom`, so that `Decoder.Decode` doesn't return `io.EOF` for a value it decoded. A syntax error stops it where it is found: what precedes it stays decoded, as in json/v2's own `Unmarshal`, where `encoding/json` leaves the target as it was (see [Relationship to `encoding/json`](#relationship-to-encodingjson)). A field promoted through a nil pointer to an unexported embedded struct is an `*UnmarshalTypeError`, as in `encoding/json`, rather than an error of jsoncolor's own, and the rest of the object is decoded. Each object and array keeps only the first such error from its members, and gives only that one its part of the path, so an input of many errors allocates in proportion to its length, as in Go 1.27.5's `encoding/json`, where Go 1.27.0 to 1.27.4's default `encoding/json` builds every error's full path (CVE-2026-97050; [#167](https://github.com/neilotoole/jsoncolor/issues/167)).
- Bumped the minimum Go version from 1.25 to 1.27. jsoncolor now tracks Go 1.27's [`encoding/json`](https://pkg.go.dev/encoding/json), which is backed by json/v2 ([#90](https://github.com/neilotoole/jsoncolor/issues/90)); `golang.org/x/sys` v0.50.0 alone requires Go 1.26. CI tests on Go 1.27 and runs `golangci-lint` v2.15.0 (action `v9`).
- [#90](https://github.com/neilotoole/jsoncolor/issues/90): Invalid UTF-8 in a string is now encoded as the raw replacement character U+FFFD instead of the `\ufffd` escape, matching `encoding/json` in Go 1.27. Both forms decode to the same string, but the output bytes differ.
- [#98](https://github.com/neilotoole/jsoncolor/issues/98): Built with `GOEXPERIMENT=nojsonv2`, jsoncolor behaves as with Go 1.27's default `encoding/json`, apart from differences in the standard library's own types and functions (see [Relationship to `encoding/json`](#relationship-to-encodingjson)). In particular, an invalid `json.Number`, `errors.ErrUnsupported` from a marshaling method, and invalid `MarshalJSON` output or `RawMessage` fail with the same errors in both modes; for the last, jsoncolor now produces Go 1.27's `*SyntaxError` message and offset itself rather than calling `encoding/json`'s `Compact`. CI now also builds and tests in that mode.
- Struct tags are parsed as in Go 1.27's `encoding/json`, which uses json/v2's parser. A tag name may be any text up to the first comma that has no backslash, quote or backtick, such as `💥` or `x;y`; invalid UTF-8 in it is written as U+FFFD. If there's one of those characters, the name is the Go identifier the tag starts with (`a-b'c` names the field `a`), and if the tag doesn't start with one (`1a\b`), the field keeps its Go name. Options are recognized by their leading identifier (`omitempty ` with a trailing space counts). json/v2's `case:strict` makes a field decode only from a member with exactly its name. Previously a name with a character outside a short list made the field fall back to its Go name, and such a fallback, unlike in `encoding/json`, still dominated as a tagged name. Tags already valid before are unaffected. json/v2's `embed` option, on a field with no name, discards the field's other options, as in `encoding/json` ([#103](https://github.com/neilotoole/jsoncolor/issues/103)), and the `format` option fails ([#104](https://github.com/neilotoole/jsoncolor/issues/104)).
- [#104](https://github.com/neilotoole/jsoncolor/issues/104): A struct with a field tagged with json/v2's `format` option, such as a field `T` tagged `json:"t,format:RFC3339"`, now fails to encode and decode, as in Go 1.27's `encoding/json`, which supports the option only through json/v2's own API. `Marshal` returns an `*UnsupportedValueError` (``json: unsupported value: Go struct field T has unsupported `format` tag option``), and decoding a JSON object into the struct returns an `*UnmarshalTypeError` whose `Err` gives the same reason; decoding stops there. Decoding `null` still succeeds. A struct that inlines such a field, by Go embedding or the `embed` option, fails too, and the error names the struct that declares the field. So does a map whose keys are such a struct, or a pointer to one, unless the key has a text method: `encoding/json` reports the option before the key's invalid member name. The option is discarded, and nothing fails, when its value is empty (`format:`), on a field with `embed` and no name, on a field `encoding/json` skips (unexported, or tagged exactly `-`), and on a type with its own `MarshalJSON` or `UnmarshalJSON`, which is used instead. Previously the option was ignored.
- [#109](https://github.com/neilotoole/jsoncolor/issues/109): [`Decoder.InputOffset`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Decoder.InputOffset) reports the offset just past the last value decoded, as `encoding/json` does: 1, not 2, after decoding the first value of `1 2`. It no longer counts the whitespace after the value, which [`Decoder.Buffered`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Decoder.Buffered) now starts with, and an error, including `io.EOF`, doesn't move it. Code that used the offset to resume reading gets smaller values than before. Whitespace that filled the rest of the read buffer is now counted too; it wasn't before. Unlike `encoding/json`, which buffers all of it, whitespace that fills the buffer is dropped as it's read, so `Buffered` may start part-way through a run of it if `Decode` fails just after it (see [Relationship to `encoding/json`](#relationship-to-encodingjson)).
- [#90](https://github.com/neilotoole/jsoncolor/issues/90): [`Unmarshal`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Unmarshal) and [`Parse`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Parse) check the target before the input, as Go 1.27's `encoding/json` does: a target that isn't a non-nil pointer fails with `*InvalidUnmarshalError` even when the input is malformed. Previously malformed input was reported first, as a `*SyntaxError`.
- [#90](https://github.com/neilotoole/jsoncolor/issues/90): A JSON string that isn't valid base64, decoded into a byte slice, fails with an `*UnmarshalTypeError` (`json: cannot unmarshal string into Go value of type []uint8: illegal base64 data at input byte 0`) that wraps the `base64.CorruptInputError`, as in Go 1.27's `encoding/json`. Previously the `CorruptInputError` was returned itself; `errors.As` still finds it. With `GOEXPERIMENT=nojsonv2`, whose `UnmarshalTypeError` has no `Err` field, the error is a wrapper that unwraps to both. The errors for a named byte slice type, such as `type B []byte`, now name that type rather than `[]uint8`, as do those for a slice of a byte type with an `UnmarshalJSON` or `UnmarshalText` method.
- [#108](https://github.com/neilotoole/jsoncolor/issues/108): A `time.Time` that RFC 3339 can't represent, with a year outside 0–9999 or a zone offset of 24 hours or more, fails to encode, as in `encoding/json`, as a value or as a map key: the error is a `*MarshalerError` (`json: error calling MarshalJSON for type *time.Time: year outside of range [0,9999]`). Previously it was written anyway, as `"10000-01-01T00:00:00Z"`. Decoding a JSON string that isn't a valid time returns the `time` package's `*time.ParseError`, as `encoding/json` does, instead of an `*UnmarshalTypeError`. Times are still colored with `Colors.Time`.
- [#108](https://github.com/neilotoole/jsoncolor/issues/108): A `time.Duration` is decoded as an `int64` count of nanoseconds, as in `encoding/json`. A JSON string such as `"1s"`, previously parsed with `time.ParseDuration`, now fails with an `*UnmarshalTypeError`. That error, and the one for a number that isn't an `int64` (`1.5`), names `time.Duration` as the type, not `int32`.
- [#90](https://github.com/neilotoole/jsoncolor/issues/90): A struct field with the `,string` option, of a bool, integer, float or string type or a pointer to one, decodes as in Go 1.27's `encoding/json`. A quoted integer or float is parsed in Go's syntax, so `"+12"`, `"012"` and, for a float, `"NaN"` are accepted. A quoted string must hold exactly one JSON string, such as `"\"abc\""`. `null`, bare or quoted, leaves the value as it is, and sets a pointer to `nil`. Every other value is an `*UnmarshalTypeError` with `encoding/json`'s `Value`, `Type` and `Err`, leaving the value as it is: `"number"`, `"bool"`, `"object"` or `"array"` for a value that isn't a JSON string; `number abc` for a quoted value that isn't a number; `string "1"` for a bool, wrapping `strconv.ErrSyntax`; and `string` for a string that isn't one JSON string, wrapping the `*SyntaxError`. Previously most of these were plain errors (`json: invalid use of ,string struct tag, …`) or a `*SyntaxError`, and a number with a `+` sign was rejected. A `json.Number` field with the option reports a value that isn't a JSON string the same way; previously that error's `Value` held the rest of the input after the value. As for every `*UnmarshalTypeError` from a struct field, its `Field` and `Struct`, and so its message, still differ from `encoding/json`'s.
- [#107](https://github.com/neilotoole/jsoncolor/issues/107): Map keys decode as in Go 1.27's `encoding/json`. An integer or floating-point key is parsed in Go's syntax, as a quoted number with the `,string` option is, so `{"+1":1}` and `{"01":1}` into a `map[int]int` give the key `1`, and the name `"null"` gives the zero key. A key that isn't a number of the key's type, such as `"1e2"` for an `int`, `"300"` for an `int8` or `"-1"` for a `uint8`, is an `*UnmarshalTypeError` whose `Value` is `number` and the name, and whose `Type` is the key type; previously it was a `*SyntaxError` about the `:` after the key. Keys of the types Go 1.27 newly allows decode too: floating-point, `any` and other interfaces without methods, which hold the name as a string, and pointers, which are allocated, with what they point to decoded as a key; a slice of bytes behind a pointer, such as `*[]byte` or `*json.RawMessage`, decodes from base64, whatever methods its element type has. Any other key type without `UnmarshalText`, such as `bool`, a struct, an array or an interface with methods, is an `*UnmarshalTypeError` for each key, with `Value` `string` and the key type as `Type`; the map still decodes from `{}` and `null`. Previously each of these map types was an `*UnmarshalTypeError` for the whole map, even for `{}` and `null`. As before, decoding stops at the first key or value that fails: a map that was nil is left nil, one that wasn't keeps the members decoded before it, and nothing after it is decoded. `encoding/json` goes on to decode the rest of the input.
- [#107](https://github.com/neilotoole/jsoncolor/issues/107): `null` decoded into a value that isn't a pointer, whose type has a pointer-receiver `UnmarshalJSON` method, calls the method with `null`, as in Go 1.27's `encoding/json`, at the top level and as a struct field, slice or array element, or map value. Previously the value was left as it was. A pointer is still set to `nil` without calling the method.
- [#107](https://github.com/neilotoole/jsoncolor/issues/107): A JSON array shorter than a Go array leaves the rest of the Go array zero, as in `encoding/json`: `[1]` decoded into `[3]int{7, 8, 9}` is `[1 0 0]`, where it was `[1 8 9]`, and `[]` zeroes the whole array. An empty JSON array decoded into a slice is a new empty slice with no capacity, rather than the old slice cut to length 0, so it no longer shares the old slice's backing array.
- [#107](https://github.com/neilotoole/jsoncolor/issues/107): An interface holding a nil pointer is decoded into as if it were nil, as in `encoding/json`: `{"B":2}` decoded into an `any` holding `(*T)(nil)` gives a `map[string]any`. Previously it was an `*InvalidUnmarshalError`. A named empty interface type, such as `type Payload any`, is now decoded as `any` is: one holding a nil pointer behaves as above, and one holding a value that isn't a pointer is replaced by the decoded value, where it was an `*UnmarshalTypeError`. An interface type with methods holding a nil pointer is an `*UnmarshalTypeError`, as in `encoding/json`, where it was an `*InvalidUnmarshalError`.
- [#107](https://github.com/neilotoole/jsoncolor/issues/107): A JSON string holding a valid number, such as `"1.5"`, decodes into a `json.Number`, as in Go 1.27's `encoding/json`. Any other string, such as `"abc"` or `" 1"`, is an `*UnmarshalTypeError` (`json: cannot unmarshal string "abc" into Go value of type json.Number: invalid syntax`) that wraps `strconv.ErrSyntax`. Previously every JSON string was an `*UnmarshalTypeError` for a `json.Number`. A `json.Number` field with the `,string` option takes `null` or one such JSON string, as in Go 1.27's `encoding/json`: `{"N":"12"}` is `12`, and both `{"N":"\"12\""}` and `{"N":12}` are errors. With `DontCopyNumber`, a `json.Number` decoded from a JSON string without escapes shares the input's memory, as one decoded from a JSON number does.
- Dependency bumps: `github.com/mattn/go-colorable` v0.1.15 → v0.1.16, `golang.org/x/sys` v0.47.0 → v0.50.0, `golang.org/x/term` v0.45.0 → v0.48.0.
- Benchmarks: removed `BenchmarkTypeFieldsCache`, a stdlib port that timed an empty stub while building a million permanent `reflect` types, which slowed every later benchmark in the same run (a one-iteration pass of the whole suite drops from about 42s to 2s). Added `BenchmarkEncodeString`, and [`scripts/benchcmp.sh`](scripts/benchcmp.sh) to compare the working tree against a base revision, with alternating rounds and benchstat. Its `short` suite of end-to-end benchmarks takes about 3 minutes and its `long` suite, every top-level benchmark the working tree has with its sub-benchmarks, about 12 against v0.10.1 and 14 against `master`; `-x` leaves test files out of a base whose tests no longer compile; see [`CONTRIBUTING.md`](CONTRIBUTING.md).

The following changes bring the encoder's handling of marshaling methods in line with `encoding/json` in Go 1.27 ([#90](https://github.com/neilotoole/jsoncolor/issues/90)). They can change output or error types for code that relied on the previous behavior:

- **Method precedence.** A value uses the first of `MarshalJSONTo`, `MarshalJSON`, `AppendText`, `MarshalText` that its type has, or that its pointer type has when the value is addressable. Previously a value-receiver `MarshalText` could win over a pointer-receiver `MarshalJSON` on an addressable value; now `MarshalJSON` is used. Fields reached through an embedded struct pointer (`struct{ *Inner }`) count as addressable, so their pointer-receiver methods now apply.
- **Interface fields.** A field of interface type is encoded by the methods of the value it holds, not those its interface type declares: a field of type `encoding.TextMarshaler` holding a value with `MarshalJSON` now uses `MarshalJSON`. As in `encoding/json`, a field whose type is exactly `json.Marshaler`, `encoding.TextMarshaler` or `encoding.TextAppender` and that holds a nil pointer still calls that method on the nil pointer; if it fails, the `*MarshalerError` names the receiver type `encoding/json` names, such as `*struct { json.Marshaler }`.
- **The `string` option.** A `,string` field whose type has a marshaling method is encoded by the method alone, and one with an unmarshaling method is decoded by it alone, as in `encoding/json`. Previously the method's output was quoted again (`"\"app\""` instead of `"app"`).
- **`MarshalJSON` output and `RawMessage`.** As in `encoding/json`, the output must be exactly one JSON value: `nil` output, previously written as `null`, and a value followed by more data (`1 2`), previously truncated to the first value, are now errors. Surrounding whitespace, previously an error, is accepted. A [`RawMessage`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#RawMessage), which `encoding/json` encodes through its `MarshalJSON` method, is checked the same way: leading whitespace is accepted, and trailing data is an error, both previously the reverse. With `TrustRawMessage`, either is still written unvalidated.
- **String-kind map keys.** A map key whose type has string kind is written as its string, even when the type has `MarshalText` or `AppendText`, and also when it is held in an interface-typed key; previously `MarshalText` was called. A map key of integer kind is written as its decimal number even when its type has `MarshalJSON`, which `encoding/json` never uses for keys; previously `MarshalJSON` was called.
- **Map key color.** Keys written through `MarshalText` or `AppendText` are colored by `Colors.Key`, like every other key, rather than by `Colors.TextMarshaler`.
- **Map key order.** A map whose keys are written through `MarshalText` or `AppendText`, or whose string-kind key type has marshaling methods, is sorted by the member name as written, with each invalid UTF-8 byte already replaced by U+FFFD; previously by the raw text. Plain `string` keys still sort by their raw bytes. A key's method now runs once per key; previously it ran again while sorting, and an error from that call was ignored.
- **Unsupported map keys.** A map whose key type cannot be an object member name (`bool`, a struct or array without a text method, or a nil interface or pointer) is encoded as `{}` when empty, and otherwise fails with the `*UnsupportedValueError` that `encoding/json` returns, whose message gives the map's JSON pointer and the output offset (`jsontext: object member name must be a string within "/M" after offset 7`); as there, its `Value` is unset. A complex, chan or func key type fails with `*UnsupportedTypeError` when the map has members. Previously every such map, even an empty one, failed with `*UnsupportedTypeError`.
- **Nesting depth and cycles.** As in `encoding/json`, a value nested more than 10000 JSON objects and arrays deep fails with a `*SyntaxError` ("exceeded max depth") giving the output offset; when the deep part comes from `MarshalJSON`, `MarshalJSONTo` or a `RawMessage`, it is wrapped in a `*MarshalerError`. Within a `MarshalJSONTo` method's output, the offset counts the output as the method wrote it, before whitespace is dropped and HTML characters escaped, as in `encoding/json`. jsoncolor finds it by calling the method again through `encoding/json`, as deep as its value sits. If the method then doesn't fail with the same error, because what it writes depends on where it is called (jsoncolor calls it as a top-level value), the offset jsoncolor found first stands, and `encoding/json`'s error may differ too. As in `encoding/json`, an empty map or slice is exempt in unindented output. A cyclic value fails with an `*UnsupportedValueError` ("encountered a cycle via *T", with `Value` the pointer, map or slice that was found again, as in Go 1.27.5, where Go 1.27.0 to 1.27.4's default `encoding/json` leaves it unset) once it is nested more than 1000 objects and arrays deep, which a cycle through a map or slice always is. Previously there was no limit, and every cyclic value overflowed the stack, killing the process. A cycle through pointers and interfaces alone (`c = &c` for an `any` c) opens no objects or arrays, so, as in `encoding/json`, it still overflows the stack unless it is already nested more than 1000 deep. Past that depth, jsoncolor treats 8191 pointers followed in a row as a cycle, and fails if they are not one, where `encoding/json` would follow them; a cycle of 8191 or more pointers fails the same way, with jsoncolor's own message and `Value` unset.
- **Infinity.** Encoding an infinite float fails with the message `+Inf` or `-Inf`, as in `encoding/json`, instead of `inf`.
- **Method errors.** An error from `MarshalJSON`, `MarshalText` or `AppendText`, and invalid JSON returned by `MarshalJSON` or held in a `RawMessage`, is returned as a [`*MarshalerError`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#MarshalerError) naming the method and the receiver's pointer type, which unwraps to the original error. A syntax error in that output is reported at its offset in the output as a whole. As in `encoding/json`, `errors.ErrUnsupported` from one of those methods is replaced by an error saying the method may not return it. Previously the method's error was returned unwrapped, and invalid `MarshalJSON` output or `RawMessage` as an `*UnsupportedValueError`.
- **Invalid `json.Number`.** A [`Number`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Number) that is not a valid JSON number (`"01"`, `"0x10"`, `"abc"`) fails with `encoding/json`'s `*MarshalerError`. Previously the first two were written as is, producing invalid JSON, and the last failed with a `*SyntaxError`.
- **U+2028 and U+2029 in `MarshalJSON` output and `RawMessage`.** As in Go 1.27's `encoding/json`, LINE SEPARATOR and PARAGRAPH SEPARATOR in their strings and member names are always written as `\u2028` and `\u2029`, as they already were in strings jsoncolor encodes itself. Previously they were escaped only with `EscapeHTML` (as with `Encoder.SetEscapeHTML(true)` or `Marshal`), so `Append` without that flag, and an `Encoder` with `SetEscapeHTML(false)`, wrote them raw. A `RawMessage` written unchecked with `TrustRawMessage` that turns out not to be valid JSON has them escaped too, wherever they are, also with `EscapeHTML`. A `RawMessage` passed to `Append` that lies in the spare capacity of the buffer it appends to, as with `Append(buf[:0], RawMessage(buf), …)`, is copied before it is written, so the output no longer overwrites it while it is read; previously it could come out corrupted with colors, `EscapeHTML` or indentation. So is the output of a `MarshalJSON` method that lies there. `Append` now documents that other memory the value refers to shouldn't share that spare capacity: earlier output can overwrite it before it is read, as it can a `RawMessage` in a struct.

#### Fixed

- [#162](https://github.com/neilotoole/jsoncolor/issues/162): Where a value-receiver `MarshalJSONTo` method declines with `errors.ErrUnsupported`, an addressable value, such as one reached through a pointer or in a slice, is encoded with its type's pointer-receiver methods, as Go 1.27's `encoding/json` encodes it: its `MarshalJSON` or `MarshalText`, or, without one, its fields' pointer-receiver methods. Previously jsoncolor encoded such a value as one that isn't addressable. A value that isn't addressable is still encoded so, as in `encoding/json`.
- [#139](https://github.com/neilotoole/jsoncolor/issues/139), [#158](https://github.com/neilotoole/jsoncolor/issues/158): A value's `UnmarshalJSONFrom` method reads the document's own `jsontext.Decoder`, at the value, as in Go 1.27's `encoding/json`, rather than a decoder of the value alone. Its `InputOffset`, `StackPointer` and `StackDepth` are those in the document, and an error the method gets from decoding with json/v2 on it has the path and offset in the document: `X.N` at offset 13 for `{"X":{"N":"s"}}`, where jsoncolor gave `N` at offset 8. The method's json/v2 error is converted as `encoding/json` converts it, as decoding returns, with nothing added to it: one the method builds, or gets from a decoder of its own, keeps the path, offset and type it has, where jsoncolor added those of the value (`Field` `F`, the value's offset, and the method's type for `Type`). One decoder serves every method in a decode, made when the first is called, so decoding many values with the method takes about half the time it did, or less, with a few allocations in all rather than one or two per value. Like `encoding/json`'s, the decoder reads the input before each method's value too, so a document with few such values, late in a long input, takes longer: about half as long again for one after 1 MB. A field with the `,string` option still reads a decoder of its value alone, as does a value decoded through an interface that holds a pointer to it, if the type decoded into doesn't otherwise hold a value with the method; a json/v2 error from such a decoder still gets the path of the value, as before. In a decode with the document's decoder, a value's `UnmarshalJSON` or `UnmarshalText` method gets a copy of its bytes, so that a method that changes them doesn't change the input the decoder reads ([#152](https://github.com/neilotoole/jsoncolor/issues/152)).
- [#156](https://github.com/neilotoole/jsoncolor/issues/156): A `RawMessage` decoded with the `DontCopyRawMessage` flag, which `ZeroCopy` includes, still points into the input, but with a capacity of its length, so that appending to it allocates. Previously its capacity reached the end of the input, so an append wrote over the input after the value: the rest `Parse` returned, and the caller's input, changed, and a `Decoder`'s next `Decode` read the appended bytes, so that it could fail or decode a different value. The `Decoder`'s zero-copy methods now say that such a value, or string or number, is valid only until its next `Decode`, `Token` or `More`, which may reuse the memory.
- [#157](https://github.com/neilotoole/jsoncolor/issues/157): A `Tokenizer`'s `Value` has a capacity of its length, so that appending to it allocates. Previously its capacity reached the end of the input, so an append wrote over the tokens after it: appending `9` to the `1` of `[1,2]` overwrote the comma, and the `Tokenizer` then read `92` as one token, without an error.
- [#154](https://github.com/neilotoole/jsoncolor/issues/154): A json/v2 `*SemanticError` that a value's `UnmarshalJSON` or `UnmarshalText` method returns, such as one from a method that decodes with json/v2 itself, is converted as Go 1.27's `encoding/json` converts it, if it is the error that decoding returns: to an `*UnmarshalTypeError`, the error for an unknown field, or an `*InvalidUnmarshalError`, with the value decoded into as the root of its path, so that an `*UnmarshalTypeError` for a JSON pointer in it names that value's type in `Struct`. jsoncolor adds nothing else to it, as for any error from the method ([#125](https://github.com/neilotoole/jsoncolor/issues/125)), and converts a copy, so that the method's error isn't changed, where `encoding/json` changes it in place. Previously it was returned unchanged; one from `UnmarshalJSONFrom` was already converted. A `*SemanticError` that is wrapped, or that came from a reader the method read through a `jsontext.Decoder`, is still returned as it is, as in `encoding/json`, unless it holds `errors.ErrUnsupported` (see below). Converting an `UnmarshalJSONFrom` method's error, or a `*jsontext.SyntacticError` from any method, no longer changes it in place either.
- [#154](https://github.com/neilotoole/jsoncolor/issues/154): An error from a value's `UnmarshalJSON` or `UnmarshalText` method that is or wraps `errors.ErrUnsupported`, which only `UnmarshalJSONFrom` may decline with, is replaced by a new error with Go 1.27's `encoding/json`'s message for that, "UnmarshalJSON method may not return errors.ErrUnsupported" or the same for `UnmarshalText`, also with `GOEXPERIMENT=nojsonv2`, whose `encoding/json` returns it as it is. Previously it was returned as it is, or, if it came from a reader the method read through a `jsontext.Decoder`, stopped the decoding as the reader's error.
- [#152](https://github.com/neilotoole/jsoncolor/issues/152): A value's `UnmarshalJSON` or `UnmarshalText` method gets a slice whose capacity is its length, so that, as in Go 1.27's `encoding/json`, appending to it can't reach the input after the value. Previously the capacity reached the end of the input, so a method that appended to the slice wrote over the input after its value, which jsoncolor then decoded: `{"A":1,"B":2}` could decode with a different `B`, or fail with a `*SyntaxError`.
- Encoding a map whose keys may not be equal to themselves, such as NaN floats behind a `MarshalText` method (`map[K]V` where `K` is a float type with `MarshalText`), writes each key with its value, as `encoding/json` does. Previously jsoncolor looked each value up by its key, which finds nothing for a NaN, and crashed with a nil pointer dereference. Only key types that can hold a NaN (floats, complex numbers, interfaces, and arrays or structs containing them) read the values with the keys, which costs an allocation per map; other maps are unchanged.
- The `*UnsupportedValueError` for encoding NaN or an infinity holds the value in its own type, such as `float32` or a named float type, as `encoding/json` does, also for a map key. Previously its `Value` was always a `float64`.
- `Decoder.Decode` returns an error from its reader as it is, as `encoding/json` does. Previously `io.ErrUnexpectedEOF`, or an error wrapping it, became `io.EOF`, which a loop that decodes until `io.EOF` takes for the end of a stream that ended cleanly; and an error wrapping `io.EOF` partway through a value became `io.ErrUnexpectedEOF`. Only `io.EOF` itself now ends the input: a number at the end of what has been read, such as `42` when the reader then fails, was decoded as if the stream had ended, and may have been cut short. `Decode` now returns the reader's error instead, as `encoding/json` does.
- A number that is malformed after its digits, such as `1.` or `1e`, decoded into an integer is a `*SyntaxError`, as in `encoding/json`, rather than an `*UnmarshalTypeError`.
- `Unmarshal` of input with a syntax error leaves an `interface{}` holding the value it held, as `encoding/json` does, where jsoncolor set it to nil.
- Decoding input nested more than 10,000 JSON objects and arrays deep fails as it does in `encoding/json`, with a `*SyntaxError`, "exceeded max depth", whose `Offset` is just past the `{` or `[` that is one too many. That applies to `Unmarshal`, `Parse` and `Decoder.Decode`, and `Valid` reports such input as invalid. As in `encoding/json`, which checks the input before decoding it, the error is reported before an error from decoding, such as a type mismatch, and before input after the value. A syntax error earlier in the input is still reported first, and so, in `Unmarshal` and `Parse`, is a target that isn't a non-nil pointer. (`Decoder.Decode`, as in `encoding/json`, reads the value before it checks the target.) Previously the depth wasn't limited, and parsing and decoding recursed with it, so input nested deeply enough overflowed the stack, which ends the process.
- Decoding deeply nested input no longer takes time quadratic in its depth. Decoding into an `interface{}` parsed each nested value again. On an error from deep in the input, each enclosing object and array parsed itself again to find the input after it, and copied the error's `Struct` and `Field` to add its part. At 10,000 levels that took seconds, where `encoding/json` takes milliseconds.
- A JSON array decoded into a shorter Go array, whose extra elements are skipped, must have commas between them, as in `encoding/json`. Previously `[0 1]` decoded into a `[1]int` without an error.
- `null` sets a pointer to a pointer, such as a `**int` field, to nil, as Go 1.27's `encoding/json` does, also when it's non-nil. Previously jsoncolor set the innermost pointer to nil, so `{"X":0,"X":null}` left `X` non-nil.
- `null` leaves a channel, a function or a complex number as it is, as in `encoding/json`. Previously it failed with an `*UnmarshalTypeError`, as any other value still does.
- [#125](https://github.com/neilotoole/jsoncolor/issues/125): An error returned by a value's `UnmarshalJSON`, `UnmarshalText` or `UnmarshalJSONFrom` method is returned as it is, as Go 1.27's `encoding/json` returns it, also with `GOEXPERIMENT=nojsonv2`, but for the few that `encoding/json` converts (see [#129](https://github.com/neilotoole/jsoncolor/issues/129) above). Previously jsoncolor added the path of the struct field, element or map key to an `*UnmarshalTypeError` the method returned, or wrapped, by changing it in place: an error the method returned again got the path added again on each decode, concurrent decodes raced on it, and the caller got back a changed error. jsoncolor's own `*UnmarshalTypeError`s still get the path.
- [#119](https://github.com/neilotoole/jsoncolor/issues/119): Decoding a JSON array into a slice whose element type has byte as its underlying type and a value-receiver `UnmarshalJSON` or `UnmarshalText` method calls the method, as `encoding/json` does: `UnmarshalJSON` for each element, `null` included, and `UnmarshalText` for each JSON string element. Previously it panicked (`reflect: Elem of invalid type`). A pointer-receiver `UnmarshalJSON` now takes precedence over a value-receiver `UnmarshalText` on the same type, as in `encoding/json`; previously `UnmarshalText` was chosen, and failed in the same way.
- [#114](https://github.com/neilotoole/jsoncolor/issues/114): [`Decoder.Decode`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Decoder.Decode) returns as soon as the input it has read holds a complete value, or a byte that makes it invalid, instead of waiting for its 32 KiB read buffer to fill. On a stream that sends a value and then waits for a reply, such as a pipe or a network connection, `Decode` used to block until more input arrived or the stream ended. A syntax error is reported as soon as the byte that shows it has been read, also when the value arrives in several reads: the missing comma in `[1 2`, as soon as the `2` arrives. Reading a large value in small pieces stays linear in its size. Input that ends in a byte that can't be valid there, such as `{ 1`, `[tx`, `[1ex` or `"\q`, is a `*SyntaxError` that names that byte, as in `encoding/json`, rather than `io.ErrUnexpectedEOF` from `Decode` and a `*SyntaxError` for unexpected end of input from `Unmarshal`.
- Encoding a map whose key type is a pointer with `MarshalText`, or a pointer-shaped type, no longer reads invalid memory and crashes the process.
- Encoding a value whose type is an array of one pointer-shaped element (`[1]*T`, `[1]map[K]V`, or such an array of structs), or a value containing one, no longer crashes the process.
- A type that refers to itself other than through a struct, such as `type Tree map[string]Tree`, `type List []List` or `type P *P`, no longer overflows the stack when first encoded or decoded.
- Decoding into a map whose key type has `MarshalText` but no `UnmarshalText` no longer panics. A key of that type with string kind is decoded as its string, and one with integer kind from its decimal form, as in `encoding/json`; other such key types return an error (see [#107](https://github.com/neilotoole/jsoncolor/issues/107), under Changed).
- A nil key in a map whose key type is an interface is reported as an `*UnsupportedValueError`, with `encoding/json`'s message, instead of panicking or, with key sorting off, writing the invalid JSON `{null:1}`.
- `MarshalJSON` output or a `RawMessage` nested millions of levels deep fails with the depth error instead of overflowing the stack while it is parsed.
- When a map key's `UnmarshalText` fails, `Unmarshal` returns its error, as `encoding/json` does, rather than a syntax error about the input after the key. A syntax error anywhere in the input is still reported first.
- `Unmarshal` of a number with a leading zero, such as `01`, into an integer reports the digits after the zero as input after the value, as `encoding/json` does (`invalid character '1' after top-level value`), instead of an invalid leading zero. `Parse` decodes the `0` and returns what follows as the rest, as it does for any other type. A syntax error that a decoder reports now gives way to input after the value whenever the input is otherwise valid.
- Building the decoder for a map whose values are large arrays no longer allocates a zero array.
- [#94](https://github.com/neilotoole/jsoncolor/issues/94): With colors enabled, a field with the `string` option and an integer map key are colored as a whole (`Colors.Number`, `Colors.Bool` or `Colors.String` for the field, `Colors.Key` for the key), instead of having their color codes escaped into the string, which corrupted the decoded value.
- A nil pointer field with the `string` option is written as `null`, as in `encoding/json`, instead of `"null"`.
- Decoding a map whose integer key type has `UnmarshalJSON` decodes the key from its decimal form, as `encoding/json` does, instead of calling `UnmarshalJSON`. Decoding a map whose key is a pointer to a type with `UnmarshalText` allocates the key and decodes it, instead of failing.
- `omitempty` no longer omits an interface field holding a typed nil pointer or map, such as `any((*int)(nil))`; it is written as `null`, as in `encoding/json`. Only a nil interface is empty. (A typed nil func or chan is no longer omitted either, and so returns `*UnsupportedTypeError`, as `encoding/json` does.)
- An unexported embedded field given a JSON name (`` inner `json:"x"` ``) is no longer written or decoded when its type is not a struct or pointer to one, when its type (or a pointer to it) has any marshaling or unmarshaling method (`MarshalJSON`, `MarshalText`, `AppendText`, `UnmarshalJSON`, `UnmarshalText`, or json/v2's `MarshalJSONTo` and `UnmarshalJSONFrom`), or when it is tagged `omitzero` and has `IsZero`. `encoding/json` in Go 1.27 drops these fields, since it cannot call methods on an unexported field.
- [#97](https://github.com/neilotoole/jsoncolor/issues/97): A struct that embeds a struct whose fields lead back to it, as in `type B struct{ X int; P *A }` and `type A struct{ B }`, has the embedded struct's fields promoted. Previously the inner value was written without them, as `{}`, when reached through such a field.
- When decoding, a member whose name matches no field exactly goes to the field `encoding/json` chooses: the first, breadth first, whose name matches under `strings.EqualFold`. Previously names were compared lower-cased, so `{"és":1}` missed a field named `És`, and `{"s":1}` one named `ſ`; and of two such fields, the first declared won, even when more deeply embedded.
- Of struct fields with the same JSON name, jsoncolor encodes and decodes the one `encoding/json` does: the least deeply embedded, or of several at that depth, the one tagged with the name, and otherwise none. Previously two of a struct's own fields with the same name were both written (`{"x":1,"x":2}`), and a field promoted from an embedded struct was dropped when a more deeply embedded field had its name.
- The pointer-receiver methods of a struct type's fields no longer depend on where else the type appears. A struct type reached both by value and addressably (say, as a field and in a slice) used one set of field encoders for both, whichever was built first, so a pointer-receiver `MarshalJSON` could apply where it should not, or not apply where it should.
- When decoding into an interface that holds a non-nil pointer fails, the interface keeps the pointer, as in `encoding/json`. Previously it was set to nil.
- When an element of a fixed-size array fails to decode, [`Parse`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Parse) returns the input after the array, as it does for a slice, a map or a struct. Previously it returned the input after the failing element, inside the array.
- [#109](https://github.com/neilotoole/jsoncolor/issues/109): [`Encoder.Encode`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Encoder.Encode) returns the writer's error from the call whose write failed, as `encoding/json` does. Previously that call returned nil, and only later calls returned the error.
- [#109](https://github.com/neilotoole/jsoncolor/issues/109): A number at the top level of a [`Decoder`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Decoder)'s input that is split by the end of its 32 KiB read buffer is decoded whole. Previously the part in the buffer was decoded as one value, and the rest as the next: `12` could be decoded as `1` and `2`.
- [#108](https://github.com/neilotoole/jsoncolor/issues/108): A `time.Time` is decoded from its JSON string after unescaping it, as in `encoding/json`, so `"\u0032020-01-02T03:04:05Z"` decodes. Previously the escapes were parsed as part of the time, which failed.

### [v0.10.2](https://github.com/neilotoole/jsoncolor/releases/tag/v0.10.2)

A patch release with security and crash fixes, and
[`omitzero`](https://go.dev/doc/go1.24#encodingjsonpkgencodingjson). The v0.10
line is the last to support Go 1.25 and 1.26
([#134](https://github.com/neilotoole/jsoncolor/issues/134)); otherwise behavior
is unchanged from v0.10.1. v0.11.0 will require Go 1.27 and match its
`encoding/json` ([#90](https://github.com/neilotoole/jsoncolor/issues/90)).

#### Fixed

- [#134](https://github.com/neilotoole/jsoncolor/issues/134): Security: deeply nested input no longer overflows the stack, which crashed the process. Decoding fails past 10,000 levels of nesting with a `*SyntaxError`, and deep input decodes in linear rather than quadratic time.
- [#134](https://github.com/neilotoole/jsoncolor/issues/134): Fixed a number of encoder and decoder crashes, involving self-referential types, values that contain themselves, deeply nested `MarshalJSON` output, some map key and array types, and slices of a byte type with value-receiver unmarshal methods ([#119](https://github.com/neilotoole/jsoncolor/issues/119)).
- [#125](https://github.com/neilotoole/jsoncolor/issues/125): Fixed a data race when a value's unmarshal method returns the same `*UnmarshalTypeError` more than once.
- [#109](https://github.com/neilotoole/jsoncolor/issues/109): A number split by the end of the `Decoder`'s read buffer is no longer decoded as two values.

#### Added

- [#88](https://github.com/neilotoole/jsoncolor/issues/88): The `omitzero` struct tag option, as in `encoding/json` since Go 1.24. Fields already tagged `omitzero` are now omitted when zero.

### [v0.10.1](https://github.com/neilotoole/jsoncolor/releases/tag/v0.10.1)

[`MarshalIndent`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#MarshalIndent) now indents inline, and the documentation is brought up to date.
There are no exported API changes and no change to encoder output.

#### Changed

- [#77](https://github.com/neilotoole/jsoncolor/issues/77): [`MarshalIndent`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#MarshalIndent) now indents inline, using the same [`Indenter`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Indenter) as [`Encoder.SetIndent`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Encoder.SetIndent), instead of marshaling compact and re-indenting the result with [`Indent`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Indent). Output is byte-identical to before, including `MarshalIndent(v, "", "")`, which keeps [`encoding/json`](https://pkg.go.dev/encoding/json)'s line-breaking behavior rather than the [`Encoder`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Encoder)'s disable-on-empty rule; `TestMarshalIndent_Parity` pins it against the previous algorithm across the encode corpus. Measured with `BenchmarkMarshalIndent` on an Apple M1 Max under Go 1.26.5 (`-count=10`, benchstat): 59% faster on the decoded `sakila_actor.json` document and 50% faster on a slice of 1,000 synthetic records, allocating about half the bytes.
- [#75](https://github.com/neilotoole/jsoncolor/issues/75): The fixed ANSI reset that closes every colorized token is now documented, on [`Color`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Color) and [`Colors`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Colors) and in a README "Color reset" section: why output is not safe to nest inside an already-styled region, and why an attribute-specific closer cannot be computed from an opaque prefix. Documentation only.

### [v0.10.0](https://github.com/neilotoole/jsoncolor/releases/tag/v0.10.0)

Encoder correctness fixes, a fast path for uncolored output, a performance
pass against the segmentio upstream, and a stricter CI test run. There are no
exported API changes. The minor version bump signals that several of the
fixes change output at the byte level, so stored fixtures may need
regenerating; in particular, colored output from a partially populated
palette changes (see [#54](https://github.com/neilotoole/jsoncolor/issues/54)),
though nothing visible changes on a terminal.

- [#73](https://github.com/neilotoole/jsoncolor/pull/73): Backspace and form feed in strings are now written as `\b` and `\f` instead of `\u0008` and `\u000c`. This matches [`encoding/json`](https://pkg.go.dev/encoding/json) since [Go 1.22](https://go.dev/doc/go1.22#encoding/json), which made the same change; this package had kept the older spelling. Both forms decode to the same bytes, so nothing changes semantically, but output containing either character differs byte-for-byte from earlier releases. Anything that compares encoder output against stored fixtures, golden files or checksums may need those regenerated.
- [#44](https://github.com/neilotoole/jsoncolor/issues/44): Fast-path the encode walk when no colors and no indenter are set, skipping the per-token nil-receiver dispatch. Output is byte-identical to the general walk, enforced by a parity test that also covers error paths.
- [#53](https://github.com/neilotoole/jsoncolor/issues/53): [`Colors.TextMarshaler`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Colors.TextMarshaler) falls back to [`Colors.String`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Colors.String) when unset, the same way the granular punctuation fields fall back to [`Colors.Punc`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Colors.Punc). Previously an unset field produced an uncolored token followed by a stray ANSI reset.
- [#54](https://github.com/neilotoole/jsoncolor/issues/54): An empty [`Color`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Color) now emits neither a prefix nor a reset, as the [`Color`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Color) docs always promised. `&Colors{}` produces output identical to a nil palette, and [`DefaultColors()`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#DefaultColors) no longer emits a reset after every punctuation mark.
- [#56](https://github.com/neilotoole/jsoncolor/issues/56): A nil embedded struct pointer no longer leaves a double or trailing comma behind, and an indented struct whose every field is omitted encodes as `{}`, matching [`encoding/json`](https://pkg.go.dev/encoding/json).
- [#58](https://github.com/neilotoole/jsoncolor/issues/58): A failed [`Encode`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Encoder.Encode) no longer leaks indenter depth into later [`Encode`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Encoder.Encode) calls on the same [`Encoder`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Encoder).
- [#59](https://github.com/neilotoole/jsoncolor/issues/59): `omitempty` on a field promoted through an embedded struct pointer is evaluated on the promoted field, not on the pointer word. Previously zero-valued fields were emitted, and with the embedded pointer as the last field the check could read past the end of the struct.
- [#62](https://github.com/neilotoole/jsoncolor/issues/62): `map[string]RawMessage` with an invalid value now returns an error when map keys are unsorted instead of silently emitting invalid JSON. All map branches now roll the output buffer back to its entry length on error.
- CI runs the test suite under the race detector as well, which enables `checkptr` and would have caught the out-of-bounds read fixed in #59.
- [#65](https://github.com/neilotoole/jsoncolor/pull/65): Updated dependencies: `mattn/go-colorable` v0.1.15, `golang.org/x/sys` v0.47.0, and `golang.org/x/term` v0.45.0 (plus test-only `stretchr/testify` v1.12.1).
- [#66](https://github.com/neilotoole/jsoncolor/issues/66): A trusted [`RawMessage`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#RawMessage) that is not well-formed JSON no longer leaks indenter depth into later [`Encode`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Encoder.Encode) calls. End of input inside a container is now reported as a syntax error internally, so the verbatim fallback starts from a clean depth.
- [#67](https://github.com/neilotoole/jsoncolor/issues/67): A nil `[]byte` is now a single null token colored by [`Colors.Null`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Colors.Null), instead of a null nested inside the [`Colors.Bytes`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Colors.Bytes) prefix with two resets.
- [#70](https://github.com/neilotoole/jsoncolor/issues/70): Fields promoted through an embedded struct pointer are skipped before anything is written when the pointer is nil, replacing the write-then-truncate rollback. No behavior change.
- [#73](https://github.com/neilotoole/jsoncolor/pull/73): Encoder performance. Strings are scanned for escapes eight bytes at a time and copied whole when clean; integers use a dedicated base-10 formatter; `map[string]string`, `map[string]bool` and `map[string][]string` no longer go through reflect and encode with zero allocations; struct member prefixes are precomputed; and the colorized walk decides indentation once per container. A per-shape head-to-head benchmark against the segmentio upstream, `BenchmarkCmp`, is included.

Taken together, the changes in this release alter encode time against v0.9.1 as follows, measured with `BenchmarkCmp` on an Apple M1 Max (Go 1.26, interleaved runs, benchstat). The colorless and colored columns use a nil palette and [`DefaultColors()`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#DefaultColors) respectively. The segmentio upstream reference cells did not move.

| Shape                                | Colorless              | Colored |
|--------------------------------------|------------------------|---------|
| `[]string`, 43-byte ASCII            | -65%                   | -64%    |
| `map[string]string`                  | -61% (101 allocs to 0) | -59%    |
| `[]int`                              | -24%                   | -22%    |
| `[]struct`                           | -21%                   | -25%    |
| `[]string`, short                    | -13%                   | -21%    |
| `[][]any` rows of mixed values       | -14%                   | -19%    |
| Decoded Sakila JSON document (`any`) | -15%                   | -19%    |
| `map[string]any`                     | -9%                    | -14%    |
| `[]string` with escapes              | -7%                    | -10%    |
| `[]float64`                          | -3%                    | -5%     |
| `[]string`, non-ASCII                | no change              | -6%     |

`BenchmarkCodeEncoder`, the large struct document from the Go standard library's tests, is 25% faster. Across all encode benchmarks the geomean improvement is 18%.

### [v0.9.1](https://github.com/neilotoole/jsoncolor/releases/tag/v0.9.1)

Documentation and repository housekeeping; no functional changes to the library.

- Add a package doc comment so [pkg.go.dev](https://pkg.go.dev/github.com/neilotoole/jsoncolor) shows a package overview.
- Add `CONTRIBUTING.md`, a Contributor Covenant `CODE_OF_CONDUCT.md`, and GitHub issue and pull request templates.
- Refresh `SECURITY.md`: update supported versions and switch to private vulnerability reporting.
- Restrict the CI workflows' `GITHUB_TOKEN` to least-privilege (`contents: read`) permissions.
- README: add Contributing and License sections, and point the release badge at the changelog.

### [v0.9.0](https://github.com/neilotoole/jsoncolor/releases/tag/v0.9.0)

- [#16](https://github.com/neilotoole/jsoncolor/issues/16): Add individually-configurable punctuation color fields — `Colors.Brackets`, `Colors.Braces`, `Colors.Comma`, and `Colors.Colon` — each falling back to `Colors.Punc` when unset, so existing configs are unaffected.
- [#19](https://github.com/neilotoole/jsoncolor/issues/19): Fix nondeterministic object key order when encoding `RawMessage`. Values are now re-encoded via on-the-fly tokenization, preserving source key order, instead of round-tripping through a `map`.
- [#37](https://github.com/neilotoole/jsoncolor/issues/37): Exported the `indenter` type (now `Indenter`) and added the `NewIndenter` constructor, so external callers can construct the indenter argument accepted by `Append`. The `Append` signature now reads `Append(b []byte, x interface{}, flags AppendFlags, clrs *Colors, indentr *Indenter)`.

### [v0.8.0](https://github.com/neilotoole/jsoncolor/releases/tag/v0.8.0)

- Bumped minimum Go version from 1.17 to 1.25.
- Updated dependencies to latest: `fatih/color` v1.19.0, `mattn/go-colorable` v0.1.14, `golang.org/x/sys` v0.45.0, and `golang.org/x/term` v0.43.0 (plus test-only `stretchr/testify` v1.11.1 and `segmentio/encoding` v0.5.4).
- Migrated the `golangci-lint` config to the v2 format; CI now runs `golangci-lint` v2.12.2 (action `v8`) and the test matrix targets Go 1.25 and 1.26.
- Modernized internal code to satisfy the updated linters (e.g. `reflect.Ptr`→`reflect.Pointer`, `io/ioutil`→`io`, `unsafe.Slice`/`unsafe.StringData` for string/byte conversion). No behavior change.

### [v0.7.2](https://github.com/neilotoole/jsoncolor/releases/tag/v0.7.2)

- [#38](https://github.com/neilotoole/jsoncolor/issues/38): Fix `TestCodec` failure on Go 1.22+ and update CI.
  - Use semantic JSON comparison in `TestCodec` to handle stdlib escape sequence changes.
  - Bump minimum Go version from 1.16 to 1.17.
  - Update CI workflows: expand test matrix to Go 1.17/1.24/1.26, fix `golangci-lint` workflow.

### [v0.7.1](https://github.com/neilotoole/jsoncolor/releases/tag/v0.7.1)

- [#27](https://github.com/neilotoole/jsoncolor/pull/27): Improved Windows terminal color support checking.

### [v0.7.0](https://github.com/neilotoole/jsoncolor/releases/tag/v0.7.0)

- [#21](https://github.com/neilotoole/jsoncolor/pull/21): Support for [`encoding.TextMarshaler`](https://pkg.go.dev/encoding#TextMarshaler).
- [#22](https://github.com/neilotoole/jsoncolor/pull/22): Removed redundant dependencies.
- [#26](https://github.com/neilotoole/jsoncolor/pull/26): Updated dependencies.

## Acknowledgments

- [`jq`](https://jqlang.github.io/jq/): sine qua non.
- [Go](https://go.dev): the `golang_*_test.go` files are ported from the standard library's `encoding/json` tests, `syntax.go` adapts its syntax error reporting, and `codec.go`, `tag.go` and `fold.go` adapt json/v2's struct field resolution, tag parsing and name folding. That code is under Go's BSD-style license, in [`LICENSE-GO`](LICENSE-GO).
- [`segmentio/encoding`](https://github.com/segmentio/encoding): `jsoncolor` is layered into Segment's JSON encoder. They did the hard work. Much gratitude to that team.
- [`sq`](https://github.com/neilotoole/sq): `jsoncolor` is effectively an extract of code created specifically for `sq`.
- [`mattn/go-colorable`](https://github.com/mattn/go-colorable): no project is complete without `mattn` having played a role.
- [`fatih/color`](https://github.com/fatih/color): the color library.
- [`@hermannm`](https://github.com/hermannm): for several PRs.

### Related

- [`nwidger/jsoncolor`](https://github.com/nwidger/jsoncolor)
- [`hokaccha/go-prettyjson`](https://github.com/hokaccha/go-prettyjson)
- [`TylerBrock/colorjson`](https://github.com/TylerBrock/colorjson)

## License

[MIT](LICENSE) © Neil O'Toole. Code adapted from Go is under Go's
[BSD-style license](LICENSE-GO).
