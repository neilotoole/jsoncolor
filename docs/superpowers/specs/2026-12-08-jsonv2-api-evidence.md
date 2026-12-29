# jsoncolor/v2 design: evidence and notes

Companion to the [jsoncolor/v2 design](2026-12-08-jsonv2-api-design.md). The design says what is
built and the gates it must pass. This document holds what the design
rests on: the existing package, the stdlib constraints and experiments,
the benchmarks, the alternatives considered, and notes for the builder.
The design cites the constraints by number, as in
[constraint 3](#constraint-3).

## 1. Existing package and baseline

As of `origin/master` at `ccb2b02`, after [#180](https://github.com/neilotoole/jsoncolor/pull/180)
and [#182](https://github.com/neilotoole/jsoncolor/pull/182).

- **Module and release.** The module is
  `github.com/neilotoole/jsoncolor`, at major version 0. v0.11.0 tracks Go
  1.27's `encoding/json` and requires Go 1.27. It has no json/v2 API.
- **Engine.** A fork of `segmentio/encoding/json`: a codec is built per Go
  type and cached, and encoding appends straight to a `[]byte`
  (`codec.go`, `encode.go`, `map.go`). Colors and indentation are written
  inline. Upstream segmentio has no json/v2 API and is in maintenance
  mode.
- **Flags.** Encoder behavior is selected by a small flag set,
  `AppendFlags` in `json.go` (`EscapeHTML`, `SortMapKeys`,
  `TrustRawMessage`). The type and the `Append` function that takes it are
  exported. The encoder is passed by value to every codec function and is
  kept at three words, so it also keeps its own state in spare bits of the
  flags: the nesting depth, a count of pointers followed, and one more
  (`internalFlags`, `depth.go`). `Append` clears those bits, so callers
  cannot set them. On a 32-bit platform, one bit of the word is unused.
- **Buffering.** `Encoder.Encode` builds the whole value in a pooled
  buffer and writes it once (`json.go:1159-1187`). The engine has no flush
  points inside a value, and writes nothing when encoding fails. stdlib's
  v1 `Encoder` does the same, on purpose, even in Go 1.27
  (`encoding/json/v2_stream.go:141-156`); see constraint 6.
- **Struct tags.** The root package follows Go 1.27's tags: `omitzero`,
  `embed` with its catch-all fields, and `case:ignore`/`case:strict`, and
  it reproduces stdlib's error for a non-empty `format` (`tag.go`,
  `codec.go`; [#104](https://github.com/neilotoole/jsoncolor/issues/104)).
- **Hooks called directly.** The engine calls `MarshalJSON` and the text
  methods itself (`encodeJSONMarshaler`, `encodeTextMarshaler`, and
  `encodeTextAppender` in `encode.go`).
- **The `MarshalJSONTo` bridge.** `encodeJSONMarshalerTo`
  (`encode.go:2068`) has stdlib call the method and write compact JSON to
  a pooled buffer. For a field tagged `,string`, `marshalStringTaggedTo`
  passes the field options captured from stdlib v1 to json/v2. The bridge
  passes on HTML escaping and accounts for nesting depth. The result is
  indented and colored by `appendRawMessageTokens` (`encode.go:1766`),
  which also handles `RawMessage` and `MarshalJSON` output. The method
  sees a standalone encoder, so `StackPointer` and similar methods report
  top-level state. [#182](https://github.com/neilotoole/jsoncolor/pull/182)
- **The `UnmarshalJSONFrom` bridge.** `callUnmarshalerFrom` applies the
  `,string` field options with `json/v2.UnmarshalDecode` on the document's
  decoder, preserving the field path and byte offset. [Decoding](2026-12-08-jsonv2-api-design.md#2-api) covers
  decoding for the v2 API. [#182](https://github.com/neilotoole/jsoncolor/pull/182)
- **Errors taken from stdlib.** The engine already gets some errors from
  stdlib where it cannot build them itself:
  - `legacyUnmarshalError` (`jsonv2.go:418`) passes an error through
    json/v2's `UnmarshalDecode`, so that stdlib converts it. For certain
    marshal method errors, `legacyMarshalMethodError` (`jsonv2.go:353`)
    gets the converted error by marshaling a stand-in value that returns
    the original error. [#180](https://github.com/neilotoole/jsoncolor/pull/180)
  - `marshalerToDepthOffset` (`depth.go:271`) and `rawFallbackError`
    (`jsonv2.go:556`) encode a value once more through stdlib, nested in
    as many arrays as the encoder is deep, to learn the offset stdlib
    reports. The first of these calls the user's `MarshalJSONTo` method a
    second time, on that error path only.
  - `jsontextIOErrorType` (`jsonv2.go:384`) learns an unexported error
    type by provoking the error.
- **Build tags and CI.** Files that need `encoding/json/v2` are tagged
  `//go:build goexperiment.jsonv2` (`jsonv2.go`), with a counterpart for
  `nojsonv2`. CI (`.github/workflows/go.yml`) tests the latest Go 1.27
  patch release, because patch releases change `encoding/json`: 1.27.5
  did ([#168](https://github.com/neilotoole/jsoncolor/pull/168)). It also has a `nojsonv2` job.
- **Colors.** `Colors` (`jsoncolor.go:34`) has type-aware colors besides
  the syntactic ones: `Bytes`, `Time`, and `TextMarshaler` (for values
  written through `MarshalText`/`AppendText`).
- **Tests.**
  - Eight of the root package's 24 test files are inside the package
    (`package jsoncolor`) and use unexported names.
  - `internal/golangtest` holds Go 1.27's own `encoding/json` tests (its
    `v2_*_test.go` files, which test the v1 API on the json/v2 backend),
    run against jsoncolor through a shim.
  - `known_test.go` there is the list of known differences. It is empty.
    The suite fails if an entry matches no test, or if a listed test
    passes.
  - `v2_diff_test.go` there is stdlib's list of the behavior differences
    between v1 and v2, with a test for each. It runs jsoncolor as "v1" and
    stdlib json/v2 as "v2".
- **Benchmarks.** `scripts/benchcmp.sh` compares the root package between
  a base revision (`-b`) and the working tree, in alternating rounds, with
  benchstat. It has two suites: `short` (about 3 minutes) for a change
  that may affect speed, and `long` (about 14 minutes) before a release.
  The benchmarks include values with marshal methods
  (`BenchmarkEncodeMarshalJSON`, `BenchmarkEncodeMarshalJSONTo`,
  `BenchmarkEncodeMethods`).
- **Conventions.**
  - `CONTRIBUTING.md` asks every pull request for a bullet in
    `CHANGELOG.md` that references an issue or pull request number.
  - `AGENTS.md`: the bullet goes under an `## [Unreleased]` heading, which
    is added only with its first entry. A release is an annotated tag and
    a GitHub Release, made only when the maintainer asks.
- **A known caller.** The author of [#82](https://github.com/neilotoole/jsoncolor/issues/82) maintains
  `hermannm/devlog`, which uses jsoncolor like this: `NewEncoder` on a
  buffer, `SetIndent` with a non-empty prefix, `SetColors` when color is
  on, then `Encode` (see the [caller case study](#5-case-study-for-hermannmdevlog)).

## 2. Stdlib constraints and experiments

All verified against the Go 1.27.4 source or by experiment unless marked
otherwise. The experiments were run again on Go 1.27.5 on 2026-12-12, with
the same results. Source line references are to 1.27.4.

1. <a id="constraint-1"></a>**Method signatures match by exact type.** `MarshalerTo` is
   `MarshalJSONTo(*jsontext.Encoder) error` with stdlib's concrete
   `Encoder`. No other type can stand in for it.
2. <a id="constraint-2"></a>**A stdlib `jsontext.Encoder` cannot carry colors.** It validates what
   is written to it, so escape codes are rejected. It also reads its own
   buffer back for duplicate-name checks and reformatting
   (`jsontext/encode.go:380,483,565`).
3. <a id="constraint-3"></a>**stdlib `Options` is closed, but not airtight.** Its one method takes
   a type from an internal package
   (`internal/jsonopts/options.go:15-18`), so an outside package cannot
   implement it directly. A struct that embeds `stdjson2.Options` does satisfy
   it. stdlib panics with `unknown option` when such a value reaches its
   `Marshal`, `JoinOptions`, `GetOption` or `jsontext.NewEncoder` (tested).
   The one outside option type stdlib accepts is the `format` opt-in of
   constraint 9, which it recognizes by method name. The maintainer
   intends to ask the Go team to accept such options ([How colors are requested](2026-12-08-jsonv2-api-design.md#2-api)).
4. <a id="constraint-4"></a>**Option values can be read.** `stdjson2.GetOption(opts, stdjson2.Deterministic)`
   returns the value of any option whose constructor is known; all 30
   boolean constructors, `WithIndent`, `WithIndentPrefix` and
   `WithMarshalers` were confirmed readable. There is no supported way to
   list what an `Options` value contains, so an option jsoncolor does not
   know by name is invisible to it. (Reflection on unexported fields can
   reveal that an unknown option is present; the design does not rely on
   that.)
5. <a id="constraint-5"></a>**`*Marshalers` is opaque.** There is no way to ask which types a
   `WithMarshalers` value covers, or to get the function for a type, so
   only stdlib can apply it. A function may cover any type, including the
   top-level value.
6. <a id="constraint-6"></a>**stdlib json/v2 streams; stdlib v1 does not.** `MarshalWrite` flushes
   to its writer when the buffer is three-quarters full, between tokens
   (`jsontext/encode.go:147-155`). One token larger than the buffer is one
   write. Measured on one 20 MB value, and on the same value with a last
   element that cannot be encoded:

   | Encoder | Writes on success | Largest write | Bytes written before the failure |
   |---|---|---|---|
   | stdlib v1 `Encoder` | 1 | 20 MB | 0 |
   | jsoncolor v1 `Encoder` | 1 | 20 MB | 0 |
   | stdlib json/v2 `MarshalWrite` | 5,003 | 4 KB | 20 MB |

   stdlib streams a sorted map too: it sorts the keys, then writes each
   value in order (`v2/arshal_default.go:887-905`). Nesting is capped at
   10,000 levels, and the limit is not configurable.
7. <a id="constraint-7"></a>**`WithIndentPrefix` applies after line breaks only.** A value encoded
   by a separate stdlib encoder can be made to sit at the right
   indentation inside a larger document; this matched stdlib byte for byte
   across 10 option sets and 6 shapes, in objects, arrays and nested
   arrays. Options given to `jsontext.NewEncoder` carry into a
   `stdjson2.MarshalEncode` that a user's method makes on that encoder.
8. <a id="constraint-8"></a>**v1 and v2 differ by a known list of options.** stdlib's v1 is v2 plus
   `DefaultOptionsV1()` (`encoding/json/v2_options.go:233`). That function
   is the authoritative list of behavior differences. The legacy options
   are accepted by json/v2's own functions.
9. <a id="constraint-9"></a>**The `format` tag is opt-in and unsettled.** Struct tag options in
   1.27 are `case`, `embed`, `omitzero`, `omitempty`, `string`, `format`
   (`v2/fields.go:497-551`). A plain call rejects a non-empty `format`
   with an "unsupported `format` tag option" error
   (`v2/fields.go:258-259`). A call that carries an option value with an
   `ExperimentalSupportFormatTag() bool` method honors it
   (`internal/jsonopts/options.go:20-23`); stdlib's source says this
   exists for the `go-json-experiment` module. The values in 1.27.4:

   | Go type | Format values |
   |---|---|
   | `time.Time` | 18 named layouts (`RFC822`, `DateOnly`, ...); `unix`, `unixmilli`, `unixmicro`, `unixnano`; any custom Go layout |
   | `time.Duration` | `units`, `sec`, `milli`, `micro`, `nano`, `iso8601` |
   | `[]byte`, `[N]byte` | `base64`, `base64url`, `base32`, `base32hex`, `base16`/`hex`, `array` |
   | floats | `nonfinite` |
   | slices, maps | `emitnull`, `emitempty` |

   The set has changed about once a year (values added in 2023 and 2025,
   removed in 2023 and 2025), and in 2026 the whole tag was moved behind
   the opt-in. User methods and functions are not given the format, and
   outside code cannot add one.
10. <a id="constraint-10"></a>**A hook skips itself with `errors.ErrUnsupported`**
    (`v2/arshal_funcs.go:35`), and stdlib then carries on as if the hook
    were not there.
11. <a id="constraint-11"></a>`encoding/json/v2` in 1.27 is an experiment that is on by default.
    The proposal (golang/go#71497) is closed under the Go1.27 milestone.
12. <a id="constraint-12"></a>**Only stdlib can create its errors correctly.** `SemanticError`'s
    `action` field is unexported (`v2/errors.go:80`) and drives the
    message: stdlib reports `cannot marshal from Go chan int`, while a
    literal with the same exported fields reports `cannot handle Go chan
    int`. A writer failure is returned as the unexported
    `*jsontext.ioError`. stdlib also picks one word of its messages at
    random per process (`cannot` or `unable to`).
13. <a id="constraint-13"></a>**One marshal function can see every value before stdlib encodes
    it, at a cost.** `MarshalToFunc(func(enc *jsontext.Encoder, v any)
    error)`, placed first in `JoinMarshalers`, is called for every value,
    can read `enc.OutputOffset()`, and can decline (constraint 10). The
    caller's own functions still run, the same number of times. But:
    - Its presence makes stdlib encode an `omitempty` field and then
      remove it if empty (`v2/arshal_default.go:1175-1177`), and encode
      map keys before sorting them. A position recorded for a value that
      is then removed points at whatever is written next.
    - It is called for map keys as well as values.
    - If a user's method makes its own encoder with the options it was
      handed, the function runs there too, with positions relative to that
      other encoder.
    - A pointer is reported twice, once for the pointer and once for what
      it points to.
    - It changes stdlib's output in two cases. A sorted map whose string
      keys contain invalid UTF-8 comes out in a different key order, and
      where invalid UTF-8 is an error, the error reports a different
      offset. Across about 45 shapes and 9 option sets this was the only
      output difference. Those shapes had no empty `omitempty` field with
      the `string` or `format` option, which stdlib then marshals: it
      fails ("invalid use of `string` tag option"), or under
      `StringifyWithLegacySemantics` writes `"\"\""` and keeps the field.
      So jsoncolor/v2 joins functions for specific types instead
      ([4.4](2026-12-08-jsonv2-api-design.md#44-type-aware-colors-on-stdlib-routes)).
      A function for a type that has no method of its own and can be
      empty, as `[]byte`, does the same for that type's fields.
    - It turns off three of stdlib's fast paths, and it is visible to a
      user's method through `enc.Options()`.
14. <a id="constraint-14"></a>**A fresh encoder needs the surrounding field or container state.**
    Under a field with the `string` option, a method's nested
    `stdjson2.MarshalEncode(enc, 5)` writes `"5"`. A fresh encoder writes `5`
    unless the bridge applies the field's options. A separate encoder
    also starts at depth zero and needs to be put in key position to
    apply the rules for a map key.
15. <a id="constraint-15"></a>**json/v2 does not sort map keys by default**, so the output for a map
    with several keys is not a fixed sequence of bytes.

## 3. Engine alternatives and benchmarks

| Engine approach | Benefit | Cost |
|---|---|---|
| **Extend the existing engine** | Preserves inline, type-aware colors and speed. | Implement v2 behavior and keep it in step with Go. |
| Fork stdlib json/v2 | Starts with stdlib behavior and can import upstream diffs. | Adds a second engine of about 14,000 lines, requires changes to the `jsontext` state machine for colors, and needs a bridge for hooks that take the stdlib encoder. |
| Wrap stdlib | Gets stdlib behavior with a small streaming color pass. | Adds the cost of scanning the encoded output. |

**Measurements.** Streaming to `io.Discard`, M1 Max, jsoncolor at v0.11.0,
Go 1.27.4, medians of 12 interleaved rounds. Map keys sorted and HTML
escaping off everywhere; all encoders byte-identical once colors are
stripped.

| Payload and mode | json/v2 plain | json/v2 with color pass | jsoncolor colored |
|---|---|---|---|
| `code.json` as structs, compact | 3.89 ms | 7.64 ms | 2.48 ms |
| `code.json` as structs, indented | 11.80 ms | 27.48 ms | 10.19 ms |
| `code.json` as `map[string]any`, compact | 7.73 ms | 11.57 ms | 7.73 ms |
| `code.json` as `map[string]any`, indented | 16.05 ms | 31.87 ms | 15.09 ms |
| 10k typed rows, compact | 3.22 ms | 5.66 ms | 1.92 ms |
| 10k typed rows, indented | 5.06 ms | 8.70 ms | 2.67 ms |

The color pass adds work to the plain stdlib call. The v1 encoder with
colors matched plain stdlib on one payload and was up to 47% faster on
the others. The stdlib wrapper took 1.5 to 3.3 times as long as v1.

How far to trust these: the color pass was an unoptimized prototype, and
the machine was under other load (load average 6 to 16), so the ratios are
indicative. The same run on the earlier base, b5fbf46, gave figures within
6% of these. None of the payloads has types with marshal methods.

<a id="option-c-in-detail-a-color-marshaler-and-a-color-writer"></a>

## 4. Color API alternatives and prototypes

| Approach | The colored call | Why not |
|---|---|---|
| A: a color writer | `jsoncolor2.MarshalWrite(jsoncolor2.NewColorWriter(w, c), v)` | Sees only bytes, so it colors by token and loses the type colors. Recognizing the writer to hand the engine the palette breaks silently when the writer is wrapped. |
| B1: a configured value | `jsoncolor2.NewColorMarshaler(c).MarshalWrite(w, v)` | Keeps the type colors, but changes the call: not drop-in. |
| B2: a v1-style `Encoder` | `enc.SetColors(c)`, `enc.Encode(v)` | Not drop-in, and the name could collide with a later stdlib `stdjson2.Encoder`. |
| C: B1 plus A's writer | both of the above | B1's call shape, plus a second API to keep stable. |
| **D: an option** | `jsoncolor2.MarshalWrite(w, v, jsoncolor2.WithColors(c))` | Chosen. Joining palettes with stdlib depends on third-party option support. |

Earlier prototypes are on the `neilotoole/jsoncolor-jsonv2*` branches.

- `5d3f799`, the first D, in `internal/v2`. Its guide introduced the
  `WithColors` call pattern and separate layouts for terminal and file
  output. Its examples use the root package's palette and the prototype's
  option wrappers. The prototype colored stdlib's finished output by
  token. The current examples show the production API. [Caller examples](2026-12-08-jsonv2-api-design.md#2-api)
  [Option D prototype guide](https://github.com/neilotoole/jsoncolor/blob/5d3f799/docs/jsonv2-user-guide.md)
- `a450fb8` (A), `92eeaef` (A recognizing its writer, with time colors),
  and `d585d73` (C, the preview at `v2/` with `ColorMarshaler`,
  `ColorWriter`, a user guide and an example). The C preview matched v1's
  colored output byte for byte on a fixture, type colors included, by the
  recovery of [Color pass and type-aware recovery](2026-12-08-jsonv2-api-design.md#44-type-aware-colors-on-stdlib-routes).

## 5. Case study for hermannm/devlog

`hermannm/devlog`, whose author opened
[#82](https://github.com/neilotoole/jsoncolor/issues/82), writes a log
attribute as indented JSON into its own buffer, colored unless colors are
off. Its code today, trimmed, and the same with `jsoncolor/v2`.
`SetIndent`'s two arguments become two json/v2 options.

```go
// Today, v1 jsoncolor.
encoder := jsoncolor.NewEncoder(buf)
encoder.SetIndent(prefix, "  ") // prefix is two spaces per level
if !h.options.DisableColors {
	encoder.SetColors(&jsonColors)
}
err := encoder.Encode(jsonValue)

// jsoncolor/v2. h.colorOpt holds a v2 palette option, or is nil.
err := jsoncolor2.MarshalWrite(buf, jsonValue,
	jsontext.WithIndentPrefix(prefix), jsontext.WithIndent("  "), h.colorOpt)
buf.writeByte('\n')
```

These observations come from the 2026-12-12 experiment with jsoncolor
v0.11.0 and Go 1.27.4.

- **v1 already handles its marshal methods.** [#82](https://github.com/neilotoole/jsoncolor/issues/82)
  asks for types that have only `MarshalJSONTo`. v0.11.0's root package
  already encodes them, colored, through the v1 code above, with the same
  output as stdlib's `MarshalIndent`. What stands in its way is the Go
  version: its `go.mod` says Go 1.26 and jsoncolor v0.10.1, and v0.11.0
  requires Go 1.27.
- **v2 defaults change the output.** Under json/v2's
  defaults, a struct with a `time.Duration` field fails ("no default
  representation"), and a map's keys come out in a different order from
  call to call. A nil slice is `[]` and HTML is not escaped. With
  `stdjson.DefaultOptionsV1()` added, the output was byte-identical to
  today's, apart from the final newline.
- **A failure leaves part of the value in its buffer.** Today a failed
  `Encode` writes nothing, and the caller then writes the value with
  `fmt` instead. json/v2's `MarshalWrite` writes what it encoded before
  the failure, and `jsoncolor/v2` will do the same once it streams (the
  preview writes nothing; [Known differences from stdlib](2026-12-08-jsonv2-api-design.md#3-compatibility-with-stdlib)). This
  caller owns its buffer, so it can cut it back on an error.

## 6. Package naming and layout rationale

The package layout follows precedents in Go and in other modules.

- It is the standard library's own convention. The `math/rand/v2` blog
  post: "a new, incompatible version of a package will use
  `that/package/v2` as its import path". `jsoncolor/v2` is to `jsoncolor`
  what `encoding/json/v2` is to `encoding/json`.
- Adoption is an import swap that mirrors stdlib's path.
- goccy/go-json (v0.12.0), the only other third-party drop-in for json/v2
  found, uses the same layout: `go-json/v2` as a plain directory in a v0
  module. The module proxy has no `go-json/v2` module, so the import
  resolves to the directory, and pkg.go.dev renders it normally.
  gorilla/rpc has long had a plain `v2` directory at its module root too.

**Module versioning**

- Go requires a module at major version 2 to have the path
  `github.com/neilotoole/jsoncolor/v2`, which this package now occupies.
  Two modules providing one package is a build error.
- **So jsoncolor never releases a module major version 2.** The module
  is at v0 today. If it reaches v1, its next breaking release after that
  is v3.
- The cost is small: under any other name, a later module v2 would make
  `jsoncolor/v2` mean "the encoding/json v1 API, second major version",
  which is the confusion to avoid.

Considered and not chosen: `jsoncolor/jsonv2` (keeps module v2 free, but
does not mirror stdlib); `jsoncolor/json2` (a bare digit reads as a
protocol version, as in `http2` or JSON-RPC's `json2`); a real v2 module
with its own `go.mod` (a second module, cross-module coupling to the shared
engine, and a v2.0.0 tag that claims stability at once).

**Why callers use stdlib's `jsontext`**

- It would mislead. A `jsoncolor/jsontext.NewEncoder` suggests a coloring
  encoder, but it would return stdlib's, which cannot emit colors
  (constraint 2).
- It would be upkeep with no function: every addition to stdlib's
  `jsontext` would need a matching alias, and a test to catch drift.
- Adding it later breaks nobody; removing it later is a breaking change.

goccy/go-json has a `jsontext` package because its `Encoder` and `Decoder`
are its own types; that does not apply here.

## 7. Notes for the builder

Starting points for the parts of the [design](2026-12-08-jsonv2-api-design.md) that it leaves to the
builder. None of this is binding; the correctness and performance gates
are.

### 7.1. Flags and the encoder

`Append` already clears the internal state bits in the current flags
word. That word has one bit left on a 32-bit platform, so the 30 v2
boolean options ([constraint 4](#constraint-4)) need separate storage.
The encoder is kept at three words because it is passed by value to
every codec function. Whether the codec cache is keyed by type and flag
set, or flags are tested at run time, is for benchstat to decide. The
root package constructs v1's error types and must build under
`nojsonv2`, which bears on how much of a codec the two APIs can share.

The engine takes the root package's `*Colors` today. A `jsoncolor/v2`
palette can reach it by a conversion per call, or through an internal
palette type that both packages' `Colors` convert to. Benchstat decides;
the v1 performance gate holds.

### 7.2. The `MarshalJSONTo` bridge

1. Take a pooled stdlib `*jsontext.Encoder` writing to a pooled buffer.
   Give it the caller's options, plus `WithIndent` and `WithIndentPrefix`
   for the current depth ([constraint 7](#constraint-7)) when indenting,
   plus the hidden recovery function when colors need it.
2. Have stdlib call the method with that encoder.
3. Color the buffered output with the color pass and append it.

The v1 bridge already handles nesting depth, and captures and applies
stdlib's field options under a `,string` field
([Existing package and baseline](#1-existing-package-and-baseline)). Use
that technique as the starting point and check both v2 defaults and
`DefaultOptionsV1()` against stdlib. A method in map-key position is new:
under v1's rules a `MarshalJSONTo` method is never used for a key.

Streaming a method's output through, in place of buffering it, is
allowed if benchmarks or memory justify it.

### 7.3. The color pass

The pass is an `io.Writer` wrapping another writer, which colors valid
JSON as it passes through. Its input is always produced by stdlib, so it
is always valid JSON. `appendRawMessageTokens` is the buffered form the
engine already has; the v1 bridge uses it. Either may serve the v2
bridge, but given the same text the two must write the same colored
bytes.

- **State:** inside a string or not; previous byte was a backslash;
  inside a number or literal; a stack of open containers recording object
  or array, and whether the next string in an object is a key. Memory is
  proportional to nesting depth (at most 10,000), never to output size.
- **Chunks may split anywhere**, including inside a string, an escape or
  a number. State carries across `Write` calls.
- **The terminal is never left colored between writes.** A token that is
  still open at the end of a chunk is closed with a reset and reopened if
  the next chunk continues it. This also ends a trailing top-level number,
  so no `Close` call is needed. The colored bytes therefore depend on
  where chunks split; the text and the color of every character do not.
- **Plain colors** are the bytes the v1 encoder writes. A prototype
  produced output byte-identical to v1 jsoncolor's on two payloads.
- **Pre-colored input:** an unexported method lets the engine hand over
  bytes that are already colored, which pass through untouched.
- The pass tracks plain byte offsets across flushes, since recovery marks
  are recorded as stdlib output offsets.

### 7.4. Verifying recovery marks

The hidden function of [constraint 13](#constraint-13) records a mark
(an output position and a color) for a value whose Go type has a
type-aware color, then declines. A mark is applied only if it passes at
least these checks; otherwise the token keeps its plain color.

- **The right encoder.** Record only when called with the encoder
  jsoncolor created for this route. Ignore calls on any other encoder.
- **The right token.** A mark is at a token boundary, and applies to the
  value token that starts there, after punctuation and white space only.
  A mark that falls inside a token is dropped.
- **Not a removed value.** The function sees every value, so when it is
  next called at a position at or before an earlier mark, the earlier
  mark's value was removed, and the mark is dropped.
- **The expected text.** Where jsoncolor can compute what the value
  should look like without calling user code (a time, a byte slice), the
  token's text must match.
- **Keys.** A mark recorded for a map key is used up by the key, which
  keeps `Key` color.
- **Strings only.** A mark colors a string token. If the caller's own
  function writes a time as a number, it gets `Number` color.
- **Once.** Marks at the same position count once.
- **As stdlib would treat it.** A type is marked as text only where
  stdlib, under the call's options, would use its text method.

### 7.5. Errors

The main technique: have stdlib encode the failing value alone, then set
the exported position fields to the position in the real document. In an
experiment this reproduced stdlib's error in 50 of 53 comparisons (a
`chan`, a `func`, a complex number, invalid UTF-8, NaN, infinity, a
duration, a `format` tag, hook errors, bad `MarshalJSON` output, a
cycle), the inner `SyntacticError` included.

Cases it does not cover, each of which needs its own handling:

- **Nesting too deep.** The value alone is not too deep. The v1 engine
  handles this by encoding the value again, nested in as many arrays as
  the encoder is deep (`depth.go`).
- **A `MarshalJSONTo` method that writes other than one value**, where
  stdlib's message depends on whether it was a map key.
- **Errors under the legacy options**, where the position is inside the
  message text of an `UnsupportedValueError`, not in a field.
- **Writer failures**, which stdlib returns as an unexported type.
- **A text method or `MarshalJSON` that returns an error.** The engine
  calls these itself. Try the stand-in technique that the v1 engine uses
  for legacy error conversion, then set the Go type. Check the resulting
  v2 error and its fields against stdlib.

Differential tests compare errors within one process, since stdlib
varies one word of its messages per process
([constraint 12](#constraint-12)).

### 7.6. Benchmarks

Run `scripts/benchcmp.sh -b v0.11.0 -s short` for each engine change and
`-s long` before release. That script compares the root package across
revisions. The same-revision comparison of `jsoncolor/v2` against the
root package needs a separate harness; the earlier harness was a
disposable experiment.

### 7.7. Suggested order of work

1. **Groundwork:** the comparison harness for the two packages; the CI
   job for release candidates and tip; the constraints of
   [section 2](#2-stdlib-constraints-and-experiments) checked again on
   the latest Go patch release.
2. **Three spikes, thrown away afterwards.** Start with streaming inside
   the engine: encode a large slice through an internal writer entry
   point, measure the peak size of the output buffer as the slice grows,
   and compare the output with stdlib after stripping colors. Force an
   encode failure after a flush and check that v2 has written a valid
   prefix and v1 nothing. Run `scripts/benchcmp.sh -b <pre-spike-commit>
   -s short` to isolate the cost to v1. Then try obtaining stdlib errors
   in the hard cases of [7.5](#75-errors), and test hardened color
   recovery, including inside a `MarshalJSONTo` method.
3. **The color pass**, with its fuzz test.
4. **The skeleton:** the full API surface; decoding forwarded; the engine
   reachable with a flag set; the error mechanism; the differential
   harness and the ported stdlib tests running against a
   known-differences list; direct and joined palette handling.
5. **v2 semantics,** option by option, shrinking the list; then the
   `format` values.
6. **Hooks,** and the `WithMarshalers` route with color recovery.
7. **Streaming.**
8. **Release** once the gates pass.
