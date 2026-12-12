# jsoncolor: a json/v2-style API — design

- **Status:** draft, with an Option C API preview in `v2/` on this branch
  (B1's color marshaler plus A's color writer), and earlier prototypes in
  `internal/colorwriter` and `internal/v2`.
- **Date:** 2026-12-08, updated after #182 merged on 2026-12-12
- **Code reference:** `origin/master` at `ccb2b02`
- **Benchmark baseline:** `v0.11.0` (`9429883`)
- **Go:** the constraints of section 4 were checked on Go 1.27.4, and the
  experiments behind them re-run on 1.27.5 with the same results
- **Tracking issue:** [#82](https://github.com/neilotoole/jsoncolor/issues/82)
- **Decisions and the one open question:** section 10.
- [Option C prototype and user guide](#option-c-in-detail-a-color-marshaler-and-a-color-writer)
- [Option A prototype and comparison](#option-a-in-detail-a-color-writer)
- [Option D prototype and Go examples](#option-d-in-detail-colors-as-an-option)

## 1. Intent

jsoncolor today is a drop-in replacement for `encoding/json` (the v1 API)
that writes colored, optionally indented JSON, fast. As of v0.11.0 it
tracks `encoding/json` as of Go 1.27, and requires Go 1.27.

Go 1.27 also ships `encoding/json/v2` and `encoding/json/jsontext`, enabled
by default. This design adds a second, separate goal: jsoncolor offers the
json/v2 API as well, as a drop-in replacement for `encoding/json/v2`, with
colored output, without giving up the speed the v1 package has. v0.11.0's
changelog says this "will come in a later release", its README names "a
future `jsoncolor/v2` package", and [#82](https://github.com/neilotoole/jsoncolor/issues/82) asks for it.

Both APIs live in the one repository and the one Go module. The v1 package
stays at the module root and is not replaced: stdlib keeps both APIs
permanently, and so does jsoncolor.

## 2. Goals, non-goals, anti-goals

**Goals**

1. **Drop-in for `encoding/json/v2`.** Code that imports
   `encoding/json/v2` can import `jsoncolor/v2` instead and compile and
   behave the same. With colors stripped, output is what stdlib writes,
   and errors are what stdlib returns. The known exceptions are listed in
   section 6.12, and there are no others.
2. **Types written for stdlib keep working.** A type with
   `MarshalJSONTo(*jsontext.Encoder)` (stdlib's `jsontext`), or a
   `MarshalToFunc` built with stdlib, is honored unchanged. Such types
   never need to import jsoncolor.
3. **Colored output with v1 palette parity.** The type-aware v2 encoding
   API must preserve v1's color choices for equivalent values, including
   `Time`, `Bytes` and `TextMarshaler`. A `time.Time` and an ordinary
   string with identical JSON bytes must keep their respective colors.
   Preserve indentation and the existing palette semantics.
4. **Streaming where stdlib json/v2 streams.** `jsoncolor/v2` writes a
   value out as it encodes it, so memory stays bounded even for one
   enormous value. The v1 package keeps buffering each value, as stdlib's
   v1 does.
5. **Speed.** Colored `jsoncolor/v2` is about as fast as today's v1
   jsoncolor on the same data, and the v1 package does not get slower.

Priority order when these conflict: correctness, then performance, then
brevity of code.

**Non-goals**

- A general fallback to stdlib for cases the engine has not been taught.
  stdlib does the encoding only in the places section 5 names.
- A faster decoder, or decoding colored JSON (section 6.8).
- Supporting Go versions before 1.27, or builds with
  `GOEXPERIMENT=nojsonv2` (the package is excluded there; section 6.10).
- A `jsoncolor/jsontext` package (section 6.1).
- A second engine. `jsoncolor/v2` runs today's engine, generalized;
  `codec.go` and `encode.go` are not forked or rewritten (section 6.1).
- New colors, such as one per format or a `Duration` color. The design
  keeps them possible; adding fields to `Colors` later breaks nobody.
- Any change to the release mechanism, which `AGENTS.md` defines.

**Anti-goals** (these would make the work a failure even if it "works")

- A jsoncolor-specific `Encoder`, `Decoder` or `Options` type in the
  signatures that stdlib's API defines, so that user types must be written
  against jsoncolor.
- A difference from stdlib json/v2 that section 6.12 does not list.
- A wrong color: a value shown in a type-aware color it should not have.
  Opaque JSON output uses token colors.
- A public `jsoncolor/v2` that is incomplete, or markedly slower than the
  v1 API.
- A regression in the v1 package's encode speed, or any change in its
  behavior or exported API.

## 3. Current state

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
  decoder, preserving the field path and byte offset. Section 6.8 covers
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
  on, then `Encode` (section 6.3).

## 4. Constraints

All verified against the Go 1.27.4 source or by experiment unless marked
otherwise. The experiments were run again on Go 1.27.5 on 2026-12-12, with
the same results. Source line references are to 1.27.4.

1. **Method signatures match by exact type.** `MarshalerTo` is
   `MarshalJSONTo(*jsontext.Encoder) error` with stdlib's concrete
   `Encoder`. No other type can stand in for it.
2. **A stdlib `jsontext.Encoder` cannot carry colors.** It validates what
   is written to it, so escape codes are rejected. It also reads its own
   buffer back for duplicate-name checks and reformatting
   (`jsontext/encode.go:380,483,565`).
3. **stdlib `Options` is closed, but not airtight.** Its one method takes
   a type from an internal package
   (`internal/jsonopts/options.go:15-18`), so an outside package cannot
   implement it directly. A struct that embeds `json.Options` does satisfy
   it. stdlib panics with `unknown option` when such a value reaches its
   `Marshal`, `JoinOptions`, `GetOption` or `jsontext.NewEncoder` (tested).
   The one outside option type stdlib accepts is the `format` opt-in of
   constraint 9, which it recognizes by method name.
4. **Option values can be read.** `GetOption(opts, json.Deterministic)`
   returns the value of any option whose constructor is known; all 30
   boolean constructors, `WithIndent`, `WithIndentPrefix` and
   `WithMarshalers` were confirmed readable. There is no supported way to
   list what an `Options` value contains, so an option jsoncolor does not
   know by name is invisible to it. (Reflection on unexported fields can
   reveal that an unknown option is present; the design does not rely on
   that.)
5. **`*Marshalers` is opaque.** There is no way to ask which types a
   `WithMarshalers` value covers, or to get the function for a type, so
   only stdlib can apply it. A function may cover any type, including the
   top-level value.
6. **stdlib json/v2 streams; stdlib v1 does not.** `MarshalWrite` flushes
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
7. **`WithIndentPrefix` applies after line breaks only.** A value encoded
   by a separate stdlib encoder can be made to sit at the right
   indentation inside a larger document; this matched stdlib byte for byte
   across 10 option sets and 6 shapes, in objects, arrays and nested
   arrays. Options given to `jsontext.NewEncoder` carry into a
   `json.MarshalEncode` that a user's method makes on that encoder.
8. **v1 and v2 differ by a known list of options.** stdlib's v1 is v2 plus
   `DefaultOptionsV1()` (`encoding/json/v2_options.go:233`). That function
   is the authoritative list of behavior differences. The legacy options
   are accepted by json/v2's own functions.
9. **The `format` tag is opt-in and unsettled.** Struct tag options in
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
10. **A hook skips itself with `errors.ErrUnsupported`**
    (`v2/arshal_funcs.go:35`), and stdlib then carries on as if the hook
    were not there.
11. `encoding/json/v2` in 1.27 is an experiment that is on by default.
    The proposal (golang/go#71497) is closed under the Go1.27 milestone.
12. **Only stdlib can create its errors correctly.** `SemanticError`'s
    `action` field is unexported (`v2/errors.go:80`) and drives the
    message: stdlib reports `cannot marshal from Go chan int`, while a
    literal with the same exported fields reports `cannot handle Go chan
    int`. A writer failure is returned as the unexported
    `*jsontext.ioError`. stdlib also picks one word of its messages at
    random per process (`cannot` or `unable to`).
13. **One marshal function can see every value before stdlib encodes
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
    - In one case it changes stdlib's output: a sorted map whose string
      keys contain invalid UTF-8 comes out in a different key order, and
      where invalid UTF-8 is an error, the error reports a different
      offset. Across about 45 shapes and 9 option sets this was the only
      output difference.
    - It turns off three of stdlib's fast paths, and it is visible to a
      user's method through `enc.Options()`.
14. **A fresh encoder needs the surrounding field or container state.**
    Under a field with the `string` option, a method's nested
    `json.MarshalEncode(enc, 5)` writes `"5"`. A fresh encoder writes `5`
    unless the bridge applies the field's options. A separate encoder
    also starts at depth zero and needs to be put in key position to
    apply the rules for a map key.
15. **json/v2 does not sort map keys by default**, so the output for a map
    with several keys is not a fixed sequence of bytes.

## 5. Approaches

Three ways to produce v2-compliant colored output were considered.

**A. Evolve today's engine.** Teach the existing codec engine json/v2's
rules and options. Keeps inline colors (including the type-aware ones) and
the speed. Cost: v2's behavior must be reimplemented in a different engine
and kept in step with Go.

**B. Fork stdlib json/v2.** Exact behavior from the start; upstream changes
arrive as diffs (about 14k lines of non-test code). Cost: colors cannot go
into the encoder's buffer (constraint 2), so the `jsontext` state machine
needs surgery; the fork's `Encoder` is a different type from stdlib's
(constraint 1), so every user hook needs a bridge anyway; and the repo
gains a second engine.

**C. Wrap stdlib.** Call stdlib json/v2 and color its output with a
streaming pass. Exact behavior forever, very little code. Cost: speed.

**Measurements.** Streaming to `io.Discard`, M1 Max, jsoncolor at v0.11.0,
Go 1.27.4, medians of 12 interleaved rounds. Map keys sorted and HTML
escaping off everywhere; all encoders byte-identical once colors are
stripped.

| payload, mode | json/v2 plain | C: json/v2 + color pass | jsoncolor colored |
|---|---|---|---|
| `code.json` as structs, compact | 3.89 ms | 7.64 ms | 2.48 ms |
| `code.json` as structs, indented | 11.80 ms | 27.48 ms | 10.19 ms |
| `code.json` as `map[string]any`, compact | 7.73 ms | 11.57 ms | 7.73 ms |
| `code.json` as `map[string]any`, indented | 16.05 ms | 31.87 ms | 15.09 ms |
| 10k typed rows, compact | 3.22 ms | 5.66 ms | 1.92 ms |
| 10k typed rows, indented | 5.06 ms | 8.70 ms | 2.67 ms |

C can never beat the "json/v2 plain" column, and today's jsoncolor with
colors already matches or beats that column (level on one payload, up to
47% faster on the others). In practice the prototype C was 1.5 to 3.3
times slower than jsoncolor.

How far to trust these: the color pass was an unoptimized prototype, and
the machine was under other load (load average 6 to 16), so the ratios are
indicative. The same run on the earlier base, b5fbf46, gave figures within
6% of these. None of the payloads has types with marshal methods.

**Chosen by the maintainer: A, engine only.** There is no general fallback
to stdlib for cases the engine has not been taught: a gap would be slow
output under a fallback, and is wrong output without one, so the engine is
complete before `jsoncolor/v2` is public (section 9).

stdlib still does the work in four named places, each forced by stdlib's
API:

| Where | Why only stdlib can | Section |
|---|---|---|
| A call with `WithMarshalers` | `*Marshalers` is opaque (constraint 5) | 6.4 |
| A `MarshalJSONTo` method | it must be handed a stdlib encoder (constraint 1) | 6.5 |
| `MarshalEncode(enc, ...)` | the caller's encoder is stdlib's (constraint 2) | 6.6 |
| Creating error values | constraint 12 | 6.9 |

B is rejected: it has the bridge cost of A, a harder color problem, and a
second engine.

## 6. Design

### 6.1 Package layout

One module, `master` only, no long-lived version branches. The v1 API
stays in the root package.

**The v2 API is the package `github.com/neilotoole/jsoncolor/v2`** (decided
by the maintainer). It is a plain directory, `v2/`, in the one module: it
has no `go.mod` of its own and is not a separate major version. Its Go
package name is `json`, as in stdlib.

Why this path:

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

What it costs, and the rule that follows:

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

The production plan develops the encoder under `jsoncolor/internal/v2`
and promotes it to `v2/` when the gates pass (section 9). This branch puts
the Option C preview at `v2/` so a separate Go module can try the public
call shape. The preview uses stdlib for encoding and decoding.

**There is no `jsoncolor/jsontext` package** (decided by the maintainer).
Every encoder and decoder in the public API is stdlib's own type (section
6.2), so such a package could only be aliases and forwarding functions.
Callers swap one import and leave the other alone:

```go
import (
	"encoding/json/jsontext"                  // unchanged
	json "github.com/neilotoole/jsoncolor/v2" // was "encoding/json/v2"
)
```

Reasons for leaving it out:

- It would mislead. A `jsoncolor/jsontext.NewEncoder` suggests a coloring
  encoder, but it would return stdlib's, which cannot emit colors
  (constraint 2).
- It would be upkeep with no function: every addition to stdlib's
  `jsontext` would need a matching alias, and a test to catch drift.
- Adding it later breaks nobody; removing it later is a breaking change.

goccy/go-json has a `jsontext` package because its `Encoder` and `Decoder`
are its own types; that does not apply here.

**There is one engine, and it stays in the root package.** The root
package and `jsoncolor/v2` both run it, with different flag sets (section
6.4). `jsoncolor/v2` cannot see the root package's unexported code, so the
root package registers the entry points `jsoncolor/v2` needs in an
internal package, which `jsoncolor/v2` calls. The engine's files are not
moved: the root package's in-package tests keep compiling and passing
untouched, and its exported types stay what they are.

The flags that select v2 behavior are internal, and are not reachable
through `Append` or any other part of the v1 API. The engine already keeps
internal state in spare bits of its flags word, which `Append` clears
(section 3). That word has one bit left on a 32-bit platform, and json/v2
has about 30 boolean options, so the v2 flags need somewhere else to live
(section 11).

### 6.2 Public API: stdlib types wherever a type crosses into user code

`jsoncolor/v2` exports every exported identifier of `encoding/json/v2`,
with the same signatures. All 33 were confirmed re-exportable with
identical types, and values pass freely between the two packages.

- **Types are aliases of stdlib's:** `Options`, `Marshalers`,
  `Unmarshalers`, `Marshaler`, `MarshalerTo`, `Unmarshaler`,
  `UnmarshalerFrom`, `SemanticError`.
- **Variables are stdlib's values:** `ErrUnknownName`, so `errors.Is`
  works across both libraries.
- **Option constructors and helpers forward to stdlib:** `Deterministic`,
  `FormatNilSliceAsNull`, `WithMarshalers`, `JoinOptions`, `GetOption`,
  `DefaultOptionsV2`, the generic `MarshalFunc`/`MarshalToFunc`/
  `UnmarshalFunc`/`UnmarshalFromFunc`, and the rest.
- **Encoders and decoders in signatures are stdlib's**
  `*jsontext.Encoder` and `*jsontext.Decoder`.

The production engine handles `Marshal` and `MarshalWrite`.
`MarshalEncode` forwards to stdlib (section 6.6). The Option A preview
forwards all three to stdlib and exports `Color`, `Colors`, `DefaultColors`,
`ColorWriter`, and `NewColorWriter` from `jsoncolor/v2`.

### 6.3 How colors are requested (open)

This branch uses Option C, B1 with A's writer, for the public API preview.
This section shows the original alternatives against the same tasks for
comparison.

**Why it needs deciding.** In v1, jsoncolor owns the `Encoder`, so colors
are a setting on it. json/v2 has no `Encoder` type in the `json` package:
a value is encoded by a function, settings are per-call `Options`, and the
reusable object is stdlib's `jsontext.Encoder`. jsoncolor cannot add a
field or a method to any of those, so colors have no natural home.

Indentation is not part of this question. In every option it is an
ordinary json/v2 option, `jsontext.WithIndent("  ")`.

#### The options in brief

| | Where the colors go | The colored call |
|---|---|---|
| **A** color writer | on the destination | `json.MarshalWrite(json.NewColorWriter(w, colors), v)` |
| **B1** configured value | on a jsoncolor value that has the marshal functions as methods | `json.NewColorMarshaler(colors).MarshalWrite(w, v)` |
| **B2** v1-style `Encoder` | on a jsoncolor `Encoder`, as in v1 | `enc := json.NewEncoder(w)`, `enc.SetColors(colors)`, `enc.Encode(v)` |
| **D** an option | in the option list | `json.MarshalWrite(w, v, json.WithColors(colors))` |
| **C** a combination | A, plus one of the others | |

Every new name is provisional.

#### Where we are coming from

v1 jsoncolor today:

```go
enc := jsoncolor.NewEncoder(os.Stdout)
enc.SetIndent("", "  ")
enc.SetColors(colors)
err := enc.Encode(rows)
```

stdlib json/v2, which has no colors:

```go
err := json.MarshalWrite(os.Stdout, rows, jsontext.WithIndent("  "))
```

#### A real caller

`hermannm/devlog`, whose author opened [#82](https://github.com/neilotoole/jsoncolor/issues/82), writes a log
attribute as indented JSON into its own buffer, colored unless colors are
off. Its code today, trimmed:

```go
encoder := jsoncolor.NewEncoder(buf)
encoder.SetIndent(prefix, "  ") // prefix is two spaces per level
if !h.options.DisableColors {
	encoder.SetColors(&jsonColors)
}
err := encoder.Encode(jsonValue)
```

The same under each option. `SetIndent`'s two arguments become two json/v2
options, and where there is no `Encode` the caller writes the final
newline.

```go
opts := json.JoinOptions(
	jsontext.WithIndentPrefix(prefix), jsontext.WithIndent("  "))

// --- A: color writer ---
var w io.Writer = buf
if !h.options.DisableColors {
	w = json.NewColorWriter(buf, &jsonColors)
}
err := json.MarshalWrite(w, jsonValue, opts)
buf.writeByte('\n')

// --- B1: configured value ---
// h.marshaler is made once, with the colors or with nil.
err := h.marshaler.MarshalWrite(buf, jsonValue, opts)
buf.writeByte('\n')

// --- B2: v1-style Encoder ---
encoder := json.NewEncoder(buf, opts)
if !h.options.DisableColors {
	encoder.SetColors(&jsonColors)
}
err := encoder.Encode(jsonValue)

// --- D: an option ---
// h.colorOpt is json.WithColors(&jsonColors), or nil.
err := json.MarshalWrite(buf, jsonValue, opts, h.colorOpt)
buf.writeByte('\n')
```

A nil entry in an option list is ignored, by stdlib too (tested).

What this comparison leaves out, tested on 2026-12-12 with this code and
this palette, on jsoncolor v0.11.0 and Go 1.27.4:

- **This caller does not need `jsoncolor/v2`.** [#82](https://github.com/neilotoole/jsoncolor/issues/82) asks for
  types that have only `MarshalJSONTo`. v0.11.0's root package already
  encodes them, colored, through the code above, with the same output as
  stdlib's `MarshalIndent`. What stands in its way is the Go version: its
  `go.mod` says Go 1.26 and jsoncolor v0.10.1, and v0.11.0 requires Go
  1.27.
- **It does not use the type-aware colors.** Its palette leaves `Time`,
  `Bytes` and `TextMarshaler` empty, as it does `String`; only keys and
  punctuation are colored.
- **The examples have the same shape, not the same output.** Under
  json/v2's defaults, a struct with a `time.Duration` field fails ("no
  default representation"), and a map's keys come out in a different
  order from call to call (4 orders in 50 calls of a 4-key map). A nil
  slice is `[]` and HTML is not escaped. With `stdjson.DefaultOptionsV1()`
  added to `opts`, the output was byte-identical to today's, apart from
  the final newline.
- **A failure leaves part of the value in its buffer.** Today a failed
  `Encode` writes nothing, and the caller then writes the value with
  `fmt` instead. json/v2's `MarshalWrite` writes what it encoded before
  the failure, even for a small value (32 bytes for a struct with a
  3-element slice and a `chan` field), so the fallback would follow a
  fragment of JSON. `jsoncolor/v2` does the same (section 6.12). This
  caller owns its buffer, so it can cut it back on an error; a caller
  writing to an `io.Writer` cannot.

#### The same tasks under each option

The examples assume these imports. With A, `colors` is a `*json.Colors`,
and a nil palette means plain output, as in v1. In each block, every
labelled part stands alone.

```go
import (
	"encoding/json/jsontext"
	stdjson "encoding/json/v2" // only where an example mixes the two

	json "github.com/neilotoole/jsoncolor/v2"
)
```

**Task 1: one value, indented and colored, to stdout.**

```go
// --- A: color writer ---
cw := json.NewColorWriter(os.Stdout, colors)
err := json.MarshalWrite(cw, rows, jsontext.WithIndent("  "))

// --- B1: configured value ---
cm := json.NewColorMarshaler(colors)
err := cm.MarshalWrite(os.Stdout, rows, jsontext.WithIndent("  "))

// --- B2: v1-style Encoder ---
enc := json.NewEncoder(os.Stdout, jsontext.WithIndent("  "))
enc.SetColors(colors)
err := enc.Encode(rows) // also writes a newline, as v1 does

// --- D: an option ---
err := json.MarshalWrite(os.Stdout, rows,
	jsontext.WithIndent("  "), json.WithColors(colors))
```

**Task 2: color only when stdout is a terminal.** This is what a real
command-line program does.

```go
// --- A ---
var w io.Writer = os.Stdout
if isTerminal {
	w = json.NewColorWriter(w, colors)
}
err := json.MarshalWrite(w, rows, jsontext.WithIndent("  "))

// --- B1 ---
if !isTerminal {
	colors = nil
}
cm := json.NewColorMarshaler(colors)
err := cm.MarshalWrite(os.Stdout, rows, jsontext.WithIndent("  "))

// --- B2 ---
enc := json.NewEncoder(os.Stdout, jsontext.WithIndent("  "))
if isTerminal {
	enc.SetColors(colors)
}
err := enc.Encode(rows)

// --- D ---
opts := []json.Options{jsontext.WithIndent("  ")}
if isTerminal {
	opts = append(opts, json.WithColors(colors))
}
err := json.MarshalWrite(os.Stdout, rows, opts...)
```

**Task 3: colored bytes in memory.**

```go
// --- A ---
var buf bytes.Buffer
err := json.MarshalWrite(json.NewColorWriter(&buf, colors), rows)
b := buf.Bytes()
// json.Marshal(rows) has no destination, so it is always plain.

// --- B1 ---
b, err := cm.Marshal(rows)

// --- B2 ---
var buf bytes.Buffer
enc := json.NewEncoder(&buf)
enc.SetColors(colors)
err := enc.Encode(rows)
b := buf.Bytes() // ends with a newline

// --- D ---
b, err := json.Marshal(rows, json.WithColors(colors))
```

**Task 4: a stream of values to one destination**, one per line.

```go
// --- stdlib json/v2, plain, for comparison ---
enc := jsontext.NewEncoder(os.Stdout) // writes a newline after each value
for _, row := range rows {
	err := json.MarshalEncode(enc, row)
}

// --- A ---
cw := json.NewColorWriter(os.Stdout, colors)
for _, row := range rows {
	err := json.MarshalWrite(cw, row)
	_, err = io.WriteString(cw, "\n")
}

// --- B1 ---
for _, row := range rows {
	err := cm.MarshalWrite(os.Stdout, row)
	_, err = io.WriteString(os.Stdout, "\n")
}

// --- B2 ---
enc := json.NewEncoder(os.Stdout)
enc.SetColors(colors)
for _, row := range rows {
	err := enc.Encode(row)
}

// --- D ---
for _, row := range rows {
	err := json.MarshalWrite(os.Stdout, row, json.WithColors(colors))
	_, err = io.WriteString(os.Stdout, "\n")
}
```

**Task 5: one huge array, written a row at a time through a
`jsontext.Encoder`.** The caller never holds all the rows.

```go
// --- A ---
cw := json.NewColorWriter(os.Stdout, colors)
enc := jsontext.NewEncoder(cw, jsontext.WithIndent("  "))
err := enc.WriteToken(jsontext.BeginArray)
for row := range source {
	err = json.MarshalEncode(enc, row)
}
err = enc.WriteToken(jsontext.EndArray)
// Colored, but stdlib is the producer (section 6.6): this is the slower
// route of section 5, and times and byte slices get String color.

// --- B1, B2, D ---
// Not possible in color. The encoder is stdlib's and cannot carry colors
// (constraint 2), and these options have no writer to put under it.
// Under D, the colors option must not reach the encoder:
enc := jsontext.NewEncoder(os.Stdout, json.WithColors(colors)) // panics
```

To offer this task, B1, B2 or D would have to export the color writer as
well, which is option C.

**Task 6: one configuration, reused across many calls.**

```go
// --- stdlib json/v2 idiom, for comparison ---
opts := json.JoinOptions(jsontext.WithIndent("  "), json.Deterministic(true))
err := json.MarshalWrite(w, v, opts)

// --- A: options are stdlib's; colors live on each destination ---
opts := json.JoinOptions(jsontext.WithIndent("  "), json.Deterministic(true))
cw := json.NewColorWriter(w, colors)
err := json.MarshalWrite(cw, v, opts)

// --- B1: two values, the marshaler and the options ---
opts := json.JoinOptions(jsontext.WithIndent("  "), json.Deterministic(true))
cm := json.NewColorMarshaler(colors)
err := cm.MarshalWrite(w, v, opts)

// --- B2: the Encoder holds everything, for one destination ---
enc := json.NewEncoder(w, jsontext.WithIndent("  "), json.Deterministic(true))
enc.SetColors(colors)
err := enc.Encode(v)

// --- D: one value holds everything ---
opts := json.JoinOptions(jsontext.WithIndent("  "), json.Deterministic(true),
	json.WithColors(colors))
err := json.MarshalWrite(w, v, opts)
```

**Task 7: through a buffered writer.**

```go
// --- A: the order matters ---
bw := bufio.NewWriter(os.Stdout)
cw := json.NewColorWriter(bw, colors) // color writer outermost: right
err := json.MarshalWrite(cw, rows)
err = bw.Flush()

cw := json.NewColorWriter(os.Stdout, colors)
bw := bufio.NewWriter(cw) // buffer outermost: wrong, and silent
err := json.MarshalWrite(bw, rows)
// Still colored, but the engine cannot see the color writer, so the
// output is colored by scanning: slower, and times and byte slices get
// String color. Nothing reports it.

// --- B1 ---
bw := bufio.NewWriter(os.Stdout)
err := cm.MarshalWrite(bw, rows)
err = bw.Flush()

// --- B2 ---
bw := bufio.NewWriter(os.Stdout)
enc := json.NewEncoder(bw)
enc.SetColors(colors)
err := enc.Encode(rows)
err = bw.Flush()

// --- D ---
bw := bufio.NewWriter(os.Stdout)
err := json.MarshalWrite(bw, rows, json.WithColors(colors))
err = bw.Flush()
```

**Task 8: options shared with code that calls stdlib.**

```go
// --- A, B1, B2: every option value is stdlib's own ---
opts := json.JoinOptions(jsontext.WithIndent("  "), json.Deterministic(true))
b, err := stdjson.Marshal(v, opts)   // fine
enc := jsontext.NewEncoder(w, opts)  // fine

// --- D: the colors option must stay out of stdlib ---
opts := json.JoinOptions(jsontext.WithIndent("  "), json.WithColors(colors))
b, err := json.Marshal(v, opts)      // jsoncolor/v2: fine, colored
b, err = stdjson.Marshal(v, opts)    // stdlib: panic, unknown option
enc := jsontext.NewEncoder(w, opts)  // stdlib: panic, unknown option

// D, the safe pattern: keep the colors apart from what is shared.
shared := json.JoinOptions(jsontext.WithIndent("  "))
b, err := json.Marshal(v, shared, json.WithColors(colors))
b, err = stdjson.Marshal(v, shared)
```

**Task 9: carrying on after a failed encode.** `jsoncolor/v2` streams, so
a failure can leave partial output, such as an array that was never
closed.

```go
// --- A: the color writer has state ---
cw := json.NewColorWriter(os.Stdout, colors)
if err := json.MarshalWrite(cw, rows); err != nil {
	cw.Reset()
}
enc := jsontext.NewEncoder(cw)
if err := stdjson.MarshalEncode(enc, rows); err != nil {
	cw.Reset() // stdlib was the producer: cw still thinks it is in an
	           // array, and would color the next value wrongly.
}

// --- B1, B2, D: nothing is kept between calls ---
if err := cm.MarshalWrite(os.Stdout, rows); err != nil {
	// The next call starts clean.
}
```

#### Option A in detail: a color writer

Color is a property of the destination. `jsoncolor/v2` exports the writer
and palette API. `Color` and `Colors` are aliases of the root package's
types, so a v2 caller can construct and customize a palette using the v2
import. The writer uses the color pass of section 6.7.

##### Prototype results and comparison with D

The original Option A prototype used `colorwriter.New` internally. The
alternatives below use `stdjson` for `encoding/json/v2`, `json` for the
public Option A preview, and `optionjson` for the earlier Option D
prototype in `internal/v2`.

```go
layout := stdjson.JoinOptions(jsontext.WithIndent("  "), stdjson.Deterministic(true))
palette := json.DefaultColors()

// A. The palette follows the destination.
err := stdjson.MarshalWrite(json.NewColorWriter(w, palette), report, layout)

// D. The palette follows the marshal options.
err = optionjson.MarshalWrite(w, report, layout, optionjson.WithColors(palette))
```

Use the writer with a `jsontext.Encoder` to color a value written token by
token. Each row can be produced and written before the next one is read.

```go
func writeRows[T any](w io.Writer, rows iter.Seq[T], palette *json.Colors) error {
	enc := jsontext.NewEncoder(json.NewColorWriter(w, palette), jsontext.WithIndent("  "))
	if err := enc.WriteToken(jsontext.BeginArray); err != nil {
		return err
	}
	for row := range rows {
		if err := stdjson.MarshalEncode(enc, row); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndArray)
}
```

| Caller task | A prototype | D prototype |
|---|---|---|
| Write one colored value | Wrap the destination, then write to it with either package | Pass `WithColors` to `jsoncolor/v2.MarshalWrite` |
| Return colored bytes | Write through a color writer into a `bytes.Buffer` | Call `jsoncolor/v2.Marshal` with `WithColors` |
| Color a token stream | Give `jsontext.NewEncoder` the color writer | Palette options apply to `Marshal` and `MarshalWrite` |
| Share options with stdlib | Pass the same options to both packages | Keep `WithColors` in calls to `jsoncolor/v2` |
| Reuse the destination after a producer failure | Reset the writer's scanner and discard any partial output the caller can remove | Each call starts fresh. Colored `MarshalWrite` buffers the value until encoding succeeds |

The prototypes produced identical ANSI bytes for a deterministic, indented
value written in one chunk. Putting `bufio.Writer` above A changed the
chunk boundaries and preserved the text and each token's color. A also
emitted colored elements of a 1,024-element array before the closing
token arrived. Chunk tests covered split escapes, numbers, literals, and
UTF-8 runes. A caller with a buffer recovered from a failed stdlib encode
by discarding the partial value and calling `Reset`. A caller reusing a
`jsontext.Encoder` after abandoning a value must also reset the encoder.
[Prototype tests](../../../internal/colorwriter/writer_test.go)

Both prototypes use the same token coloring pass. Times and byte slices
use string color when encoded as strings. The results here cover the
writer API and streaming behavior. The proposed direct-writer engine
path would be needed to evaluate its type-aware colors and the effect of
wrapping the writer on that path.

##### Type-aware color requirement

A separate-module check encoded a `time.Time` alongside a string containing
the same RFC 3339 timestamp. With distinct palette entries, the v1 encoder
used `Time` and `String` respectively. The public API checkpoint (`a9defcf`)
and standalone stdlib JSON v2 through the writer used `String` for both.
The same check showed the loss of `Bytes` and `TextMarshaler` colors.
Stripping the ANSI codes left identical JSON in each case.

The time-color branch (`92eeaef`) prototyped this handoff. Pass a
`*ColorWriter` directly to `jsoncolor/v2.MarshalWrite`. Stdlib encodes one buffered value
and the prototype confirms time marks by position, path, and emitted
bytes. This pass covers stdlib's default RFC 3339 time strings. Calls
with experimental format tags enabled use token colors to avoid stale
marks from formatted fields that `omitempty` can remove. Caller-supplied
marshalers run first. Option C replaces the handoff with an explicit
color marshaler (below).

The release gate applies to an encoding path that has the Go value and
palette available together. In Option A, `jsoncolor/v2.MarshalWrite`
could recognize a directly supplied `*ColorWriter` and preserve the
type-aware colors as it encodes. A buffer below the color writer leaves
that handoff visible. An outer `bufio.Writer` or `io.MultiWriter` can
hide the handoff, so the supported type-aware call shape and its writer
composition contract must be explicit before release. The standalone
writer, including when used under a caller-owned stdlib `jsontext.Encoder`,
colors the JSON tokens it receives.

##### Prototype benchmarks

Eight 100 ms samples on Go 1.27.4, macOS arm64, Apple M1 Max, with
`-cpu=1`. Both implementations used the same scanner, default palette,
and deterministic settings. The write benchmarks reused the options and
the color writer. A buffered uses a reusable 4 KiB buffer between the
color writer and the destination, with `Flush` timed for each value.
Destination write counts were collected separately from the timing.

Median times to an open `/dev/null` file and writes reaching that file
per value were:

| Value and layout | A direct | A buffered | D | Writes per value (A direct / A buffered / D) | Colored bytes |
|---|---:|---:|---:|---:|---:|
| Report, compact | 24.41 µs | 1.55 µs | 1.78 µs | 55 / 1 / 1 | 241 |
| Report, indented | 32.08 µs | 1.93 µs | 2.15 µs | 71 / 1 / 1 | 279 |
| 1,024 rows, compact | 25.37 ms | 1.03 ms | 1.13 ms | 57,345 / 62 / 1 | 251,122 |
| 1,024 rows, indented | 33.40 ms | 1.47 ms | 1.55 ms | 74,754 / 77 / 1 | 313,587 |

Buffered A took 5–13% less time than D on the file destination. For the
1,024-row writes, A allocated about 52 KiB per operation, and D allocated
788–1,012 KiB. These are cumulative allocated bytes. The file test
includes system calls and isolates them from terminal rendering.

To `io.Discard`, direct A took 23–29% less time than D. When returning an
owned `[]byte`, A via a fresh `bytes.Buffer` and D via `Marshal` finished
within 6% of each other across the four cases. The amount allocated in
the byte-returning cases varied with how each buffer grew.

The original D branch at `5d3f799` used a different scanner. The shared
scanner D took 15–35% less time than original D in interleaved runs of the
`io.Discard` and owned-byte benchmarks. It also introduced an allocation
for each colored token's reset code. In a scratch run that reused the
reset bytes, the large `/dev/null` case fell from about 13,300 allocations
per value to one for buffered A and seven or eight for D. Buffered A
still took less time in both large cases. The prototype source used for
the table above retains the original reset code.

```sh
go test ./internal/colorwriter -run '^$' -bench '^BenchmarkColor(Write|Bytes)$' \
  -benchmem -cpu=1 -benchtime=100ms -count=8 > color-bench.txt
benchstat -col /impl color-bench.txt
```

[Benchmark harness](../../../internal/colorwriter/bench_test.go)

##### Proposed API trade-offs

For:

- `jsoncolor/v2` keeps the stdlib signatures and option types, and supplies
  the complete color writer API from the same import.
- The writer colors any valid JSON written to it, so it also colors the
  output of stdlib's own json/v2 and of a `jsontext.Encoder` (task 5).
  It is the only option that can.

Against:

- **Wrapping it can silently change the colors** (task 7). The proposed
  fast path recognizes the color writer by its type and has the engine
  write colors itself. If the caller wraps it (`bufio.NewWriter(cw)`,
  `io.MultiWriter`), the engine cannot see it: the output is still
  colored, but by scanning, so times and byte slices get string color, and
  it is slower. Nothing tells the caller.
- **A failed encode leaves it in the wrong state** (task 9). jsoncolor's
  engine can reset it; when stdlib or a `jsontext.Encoder` is the
  producer, the caller must call a public `Reset`.
- **It assumes its input is JSON.** A caller can write anything to an
  `io.Writer`; what happens to non-JSON input needs a contract.
- Colors differ by producer: stdlib writing into it gets string color for
  times and byte slices, `jsoncolor/v2` gets the type-aware colors.
- `Marshal` returns bytes and has no destination, so it is always plain
  (task 3).

#### Option B1 in detail: a configured value

A jsoncolor-owned value holds the colors and has the marshal functions as
methods: `Marshal`, `MarshalWrite` and, for completeness, `MarshalEncode`
(which is plain, as in section 6.6).

For:

- Explicit. There is no type detection, a wrapped writer costs nothing,
  and jsoncolor owns the whole call, so none of option A's first three
  problems arise.
- Colored `Marshal` works directly (task 3).
- Every option value stays stdlib's own (task 8).

Against:

- It adds a type and its methods, which `encoding/json/v2` does not have,
  so a colored call is not a pure import swap: `json.MarshalWrite(w, v)`
  becomes `cm.MarshalWrite(w, v)`.
- Token-by-token streaming cannot be colored (task 5).

#### Option B2 in detail: a v1-style `Encoder` in `jsoncolor/v2`

The configured value takes the shape v1 users know: it holds the writer,
the options and the colors.

For:

- The closest to today's v1 code. Moving from v1 jsoncolor is nearly
  mechanical.
- A natural home for a stream of values (task 4).
- Every option value stays stdlib's own (task 8).

Against:

- `encoding/json/v2` has no `Encoder`, so this is an addition. If stdlib
  later adds a `json.Encoder` with another shape, the names collide with
  the drop-in goal.
- Colored bytes in memory need a `bytes.Buffer`, as in v1 (task 3).
- `Encode` writes a newline after the value, which `MarshalWrite` does
  not, so the two ways of writing a value differ by a byte.
- It brings a question of its own: whether `Encode` streams, as
  `jsoncolor/v2`'s functions do, or writes each value once, and nothing
  on failure, as v1's `Encode` and stdlib's v1 `Encoder` do. The second is
  what a caller moving from v1 expects ("A real caller", above).
- Token-by-token streaming cannot be colored (task 5).

#### Option D in detail: colors as an option

Option D adds `WithColors(*jsoncolor.Colors) Options` to the proposed
`jsoncolor/v2` package. `Marshal` and `MarshalWrite` take the palette in the
same option list as indentation and other JSON settings. The original D
prototype uses the root package's `Colors` and `DefaultColors`.
`JoinOptions` combines reusable settings and `GetOption` can read back the
palette. The last `WithColors` wins, including `WithColors(nil)`, which
clears the palette.

##### Go examples for option D

The examples use `github.com/neilotoole/jsoncolor` for today's root API and
`github.com/neilotoole/jsoncolor/v2` for the proposed public API. To run the
v2 examples in this repository today, change the latter import to
`github.com/neilotoole/jsoncolor/internal/v2`.

**Print indented, colored JSON to stdout.** With today's API, configure an
encoder and call `Encode`. It writes a trailing newline.

```go
package main

import (
	"log"
	"os"

	"github.com/neilotoole/jsoncolor"
)

func main() {
	report := map[string]int{"count": 2}
	enc := jsoncolor.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.SetColors(jsoncolor.DefaultColors())
	if err := enc.Encode(report); err != nil {
		log.Fatal(err)
	}
}
```

With v2, pass the writer, value, and options in one call. `MarshalWrite`
writes the JSON value itself, so a CLI that wants a trailing newline adds
it after a successful write.

```go
package main

import (
	"encoding/json/jsontext"
	"fmt"
	"log"
	"os"

	"github.com/neilotoole/jsoncolor"
	json "github.com/neilotoole/jsoncolor/v2"
)

func main() {
	report := map[string]int{"count": 2}
	if err := json.MarshalWrite(os.Stdout, report,
		jsontext.WithIndent("  "),
		json.WithColors(jsoncolor.DefaultColors()),
	); err != nil {
		log.Fatal(err)
	}
	if _, err := fmt.Fprintln(os.Stdout); err != nil {
		log.Fatal(err)
	}
}
```

**Get colored bytes to embed in CLI output.** The root API encodes to a
buffer. This helper trims the newline added by `Encode`. The v2 helper
uses `Marshal` to get the value bytes directly.

```go
package report

import (
	"bytes"

	"github.com/neilotoole/jsoncolor"
	json "github.com/neilotoole/jsoncolor/v2"
)

func coloredBytesV1(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := jsoncolor.NewEncoder(&buf)
	enc.SetColors(jsoncolor.DefaultColors())
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

func coloredBytesV2(v any) ([]byte, error) {
	return json.Marshal(v, json.WithColors(jsoncolor.DefaultColors()))
}
```

**Use the same layout for a terminal and a file.** The caller passes
`useColor` after deciding where the output is going. A v1 encoder holds
both its destination and settings. The v2 option bundles hold only the
settings, so either bundle can be reused with any destination. Sorting
map keys is a v1 default and is requested explicitly here in v2. Both
helpers end each value with a newline.

```go
package report

import (
	"encoding/json/jsontext"
	"io"

	"github.com/neilotoole/jsoncolor"
	json "github.com/neilotoole/jsoncolor/v2"
)

func writeReportV1(w io.Writer, report any, useColor bool) error {
	enc := jsoncolor.NewEncoder(w)
	enc.SetIndent("", "  ")
	if useColor {
		enc.SetColors(jsoncolor.DefaultColors())
	}
	return enc.Encode(report)
}

var (
	plainReport   = json.JoinOptions(jsontext.WithIndent("  "), json.Deterministic(true))
	coloredReport = json.JoinOptions(plainReport, json.WithColors(jsoncolor.DefaultColors()))
)

func writeReportV2(w io.Writer, report any, useColor bool) error {
	opts := plainReport
	if useColor {
		opts = coloredReport
	}
	if err := json.MarshalWrite(w, report, opts); err != nil {
		return err
	}
	_, err := io.WriteString(w, "\n")
	return err
}
```

The plain bundle can also go to `encoding/json/v2` or
`jsontext.NewEncoder`. Keep the colored bundle within `jsoncolor/v2`.
Direct stdlib calls panic on a `WithColors` option or a bundle containing
it, even when the palette was explicitly cleared with `WithColors(nil)`.

The examples use values whose JSON representation agrees in both APIs.
The v2 functions start with stdlib v2 defaults. For example, a nil slice
encodes as `[]` by default in v2 and as `null` in the root package. A v2
caller can pass stdlib's `FormatNilSliceAsNull(true)` where it needs `null`.

##### Prototype results

The prototype in `internal/v2` encodes with stdlib and colors the buffered
result. It now uses the same token coloring pass as the A prototype.
The type-aware colors, streaming with `WithColors`, exact hook and error
parity, and performance gates are outside this API experiment.

On Go 1.27.4, `Marshal` and `MarshalWrite` produced the same bytes for a
deterministic, indented value. Stripping color codes gave the original
stdlib output, including indentation and string escapes. A standalone
caller combined a palette with stdlib options and printed ANSI-colored
output from a `MarshalJSONTo` type. The default and `nojsonv2` suites
passed with the prototype applied to `origin/master` at `ccb2b02`.
[Prototype tests](../../../internal/v2/json_test.go)

For the prototype, `MarshalEncode` returns an error when a palette is
enabled because its encoder belongs to the caller. The decode functions
accept a shared option bundle and ignore its palette.

##### How the option works

`Options` is an alias for stdlib's type. The prototype's `colorOptions`
embeds that interface to inherit its method, whose parameter type belongs
to a stdlib internal package. `WithColors` returns a wrapper carrying
only the palette. `JoinOptions` returns an ordinary stdlib option when
given ordinary options, or the same wrapper type holding both the joined
stdlib settings and the last palette. `GetOption` handles palette lookups
and forwards ordinary lookups to stdlib. On marshal and unmarshal calls,
the prototype unwraps the settings before forwarding them to stdlib.
[Prototype implementation](../../../internal/v2/options.go)

The option handling was tested with these calls.

| Call | Result |
|---|---|
| Split `WithIndent`, colors, `Deterministic(true)`; pass the rest to stdlib | colors picked out; stdlib honors the other two |
| `json.JoinOptions(WithIndent, WithColors(c1), Deterministic(true))` | one value that carries all three |
| `json.GetOption(joined, json.WithColors)` | `c1, true` |
| `json.GetOption(joined, json.Deterministic)` | `true, true` |
| `json.JoinOptions(joined, json.WithColors(c2))`, then `GetOption` | `c2, true`: a later option wins, as in stdlib |
| `json.GetOption(optionsWithoutColors, json.WithColors)` | `nil, false` |

**Stdlib interoperability.** Stdlib checks each option's concrete type
and panics on the prototype's wrapper. These calls panicked when given
the colors option or a bundle containing it.

| stdlib function | Result |
|---|---|
| `Marshal`, `MarshalWrite` | panic: unknown option |
| `Unmarshal` | panic: unknown option |
| `JoinOptions` | panic: unknown option |
| `GetOption(opts, ...)` with the option inside `opts` | panic: unknown option |
| `GetOption(plainOpts, jsoncolor's WithColors)` | panic: unknown option |
| `jsontext.NewEncoder` | panic: unknown option |

The color wrapper would be an exception to option interoperability in
section 6.2. Every `jsoncolor/v2` function that forwards options to
stdlib would need to unwrap it, including the decode functions. This also
keeps the `enc.Options()` returned to a `MarshalJSONTo` method safe to
pass to stdlib.

**Can the panic be avoided?** One way was tried, and it is worse. stdlib
accepts exactly one kind of outside option, the `format` opt-in of
constraint 9, which it recognizes by method name. Giving the colors option
that method stops the panic, but stdlib then treats the value as a
`format` setting. Tested: placed after a real opt-in, it switched the
feature off, and the call failed with `unsupported format tag option`;
returning true instead switched the feature on for a caller who never
asked. The choice is a loud panic or a silent change of behavior.

**How stable is it?**

- Compiling is safe. Embedding an interface to satisfy it is part of the
  language, and Go cannot take it away.
- The rejection at run time is deliberate, so this is unsupported use and
  stays so.
- The realistic risk is a later Go release in which more of stdlib
  inspects options: each such place is another where the panic can
  appear.

For:

- The most natural call shape: one more option, on the functions the
  caller already uses (task 1).
- Colored `Marshal` works (task 3).
- One value can hold the whole configuration (task 6).
- The only addition to the API is one function.

Against:

- The panic described under "Stdlib interoperability".
- Token-by-token streaming cannot be colored (task 5).

#### Option C: a combination

The color writer of option A, with B1, B2 or D built on it as the usual
way in. Every task above is then covered, at the price of the most API to
document and to keep stable, and of two ways to do the common thing.

#### Option C in detail: a color marshaler and a color writer

The preview pairs B1 with A's writer, and gives each one job.

```go
// B1: colors chosen by Go type, for any destination.
m := json.NewColorMarshaler(palette)
err := m.MarshalWrite(w, v, jsontext.WithIndent("  "))
b, err := m.Marshal(v)

// A: token colors for JSON another producer writes.
err = stdjson.MarshalWrite(json.NewColorWriter(w, palette), v)
```

- **`ColorMarshaler`** holds a copy of the palette and has `Marshal` and
  `MarshalWrite` methods with the stdlib signatures. A nil palette, or a
  nil `*ColorMarshaler`, forwards to stdlib. It has no `MarshalEncode`; a
  caller-owned `jsontext.Encoder` is colored by giving it the writer.
- **`ColorWriter`** colors by token only. `jsoncolor/v2.MarshalWrite` no
  longer inspects its destination, so wrapping the writer changes nothing,
  and the package-level functions are plain stdlib forwards.

This removes A's silent color change (task 7): there is one route to
type-aware colors, and it does not depend on the destination. Options stay
stdlib's own (task 8). Colored `Marshal` works (task 3). Token streaming
and stdlib's own output keep A's writer (task 5).
[User guide](../../jsonv2-color-user-guide.md) ·
[Runnable example](../../../examples/v2-colormarshaler/main.go)

##### How the preview recovers type colors

Stdlib encodes the value into a buffer. jsoncolor joins four marshal
functions after the caller's (section 6.7): `time.Time`,
`encoding.TextAppender`, `encoding.TextMarshaler`, and a catch-all for byte
slices and arrays. Each records a mark at the encoder's output offset and
declines, so stdlib encodes the value as usual. Text marks skip types with
a JSON method, which stdlib prefers. Stdlib calls the interface functions
only where it would call the method, which settles addressability. The
color pass then applies verified marks: a string token must start at the
mark's offset and JSON Pointer, and for times and bytes its text must match
what jsoncolor computes. Otherwise the token keeps its token color.

`TestColorMarshalerMatchesV1` encodes a value with a time, a string of
the same text, a byte slice, a named byte slice, a `netip.Addr`, a time
pointer, `[]any` elements, and a map of times. Its output matches v1's
encoder byte for byte, compact and indented, with distinct `Time`, `Bytes`
and `TextMarshaler` colors. Other tests cover object names (`Key`), a type
with both JSON and text methods, a caller marshaler, a `MarshalJSONTo`
method encoding on its own encoder or on a new one, omitted formatted
fields, wrapped destinations, and a nil palette. [Tests](../../../v2/colormarshaler_test.go)

Preview limits: format-tagged values get token colors when the format
experiment is enabled; a value written by user code as JSON gets token
colors, as in v1; and `MarshalWrite` buffers each value, where decision 5
calls for streaming.

##### Preview benchmarks

1,024 rows with a time and a byte slice each, colored into a fresh buffer.
Eight 100 ms samples on Go 1.27.4, macOS arm64, Apple M1 Max, with
`-cpu=1`, using `DefaultColors`. [Benchmark](../../../v2/bench_test.go)

| Layout | stdlib, plain | writer | marshaler | v1 encoder |
|---|---:|---:|---:|---:|
| Compact | 385 µs | 1.35 ms | 4.10 ms | 253 µs |
| Indented | 683 µs | 1.87 ms | 4.81 ms | 357 µs |
| Allocations, compact | 3 | 15,379 | 40,074 | 4 |

The marshaler takes 7 to 11 times as long as plain stdlib, and 13 to 16
times as long as v1. A CPU profile spreads the cost over the color pass,
the marshal functions' interface conversions for every value, allocation,
and the verification pass. The preview demonstrates behavior, not speed: the production engine
of section 6.4 writes colors as it encodes, and v1 shows the speed
available to it.

#### Summary

| | A: color writer | B1: configured value | B2: v1-style Encoder | D: an option |
|---|---|---|---|---|
| Additions to `jsoncolor/v2`'s API | writer and palette types and constructors | one type and its methods | one type and its methods | one function |
| Task 1, colored `MarshalWrite` | yes | yes | as `Encode` | yes |
| Task 3, colored bytes in memory | via a `bytes.Buffer` | `cm.Marshal(v)` | via a `bytes.Buffer` | `json.Marshal(v, ...)` |
| Task 4, a stream of values | loop | loop | built in | loop |
| Task 5, colored token streaming | yes, by scanning | no | no | no |
| Colors stdlib json/v2's output too | yes | no | no | no |
| Task 6, configuration in one value | no: options, plus a writer per destination | no: options, plus the marshaler | yes, per destination | yes |
| Task 7, a wrapped writer | colors change silently | no effect | no effect | no effect |
| Task 8, options shared with stdlib | safe | safe | safe | panic in stdlib |
| Task 9, state after a failed encode | may need a reset | none kept | none kept | none kept |
| Worst failure | wrong colors, silently | none found | none found | panic |
| Moving from v1 jsoncolor | restructure | restructure | nearly mechanical | restructure |
| Moving from stdlib json/v2 | wrap the writer | change the call | change the call | add an option |

#### What does not depend on the choice

Whichever is chosen, the color pass of section 6.7 is built: the engine
needs it for `MarshalJSONTo` output (section 6.5) and for `WithMarshalers`
calls (section 6.4). Exporting it as a writer later, under any option, is
an addition and breaks nobody.

Production engine work proceeds behind an internal entry point that takes
colors as an argument. Every option above can be a thin layer over it.
The release API checks cover the stdlib exports and the chosen color API.
A public writer also needs a contract for input that is not JSON.

### 6.4 The encode engine

`jsoncolor/v2` runs the existing codec engine, generalized.

**Options become flags.** For each call, `jsoncolor/v2` reads the caller's
options with `GetOption` (constraint 4) into an internal flag set. Each
behavior difference in `DefaultOptionsV1()` (constraint 8) is a flag; the
root package runs the engine with the v1 values, and `jsoncolor/v2` with
v2 defaults plus the caller's options. v2's stricter defaults apply:
invalid UTF-8 and duplicate names are errors, map keys are unsorted unless
`Deterministic`, nil slices and maps follow the `FormatNil*AsNull`
options, HTML is not escaped unless asked.

**Every option is implemented.** Every `Options` constructor that affects
marshaling, in `encoding/json/v2`, `encoding/json/jsontext` and
`encoding/json` (the legacy options are valid arguments to json/v2), is
implemented by the engine before `jsoncolor/v2` is public. There is no
path for "not taught yet".

**The `format` tag is implemented in the engine** (decided by the
maintainer).

- Without the opt-in option, the engine reproduces stdlib's error, as the
  v1 package does today.
- With it, the engine implements every format value of constraint 9.
- A formatted value keeps its type's color whatever JSON form it takes: a
  time written as a Unix number gets `Time` color, and bytes written as
  hex or as an array get `Bytes` color.
- The list of values is part of what jsoncolor tracks per Go release
  (section 6.11).

**A call with `WithMarshalers` is encoded by stdlib** (constraint 5):
stdlib's `MarshalWrite` encodes the call, writing into the color pass,
with the type-aware colors recovered as section 6.7 describes. This path
is slower (section 5) and is documented as such.

**Streaming.** In `jsoncolor/v2` the engine writes output as it goes:

- Container codecs (arrays, slices, structs, maps) check after each
  element whether the buffer has passed a threshold and, if so, write it
  out and start it again.
- A flush empties the buffer, so it may happen only where no enclosing
  codec still needs earlier bytes. Where stdlib itself must hold output
  back (an `omitempty` value it may remove, re-quoting for the `string`
  option), the engine may hold it too.
- A sorted map streams, as stdlib's does: the keys are sorted first, then
  each value is written in order.
- The check is governed by a flag that the root package leaves off, so v1
  keeps writing each value once, and nothing on failure.
- On failure `jsoncolor/v2` has written a prefix of the output up to the
  failure, as stdlib has. The exact length of that prefix is not required
  to match stdlib's, since it depends on buffer sizes.
- The engine keeps a count of plain bytes written, without color codes
  and across flushes, because stdlib's error offsets are in plain bytes
  (section 6.9).

### 6.5 User hooks

**`MarshalJSON` and the text methods are called directly**, as the engine
does today.

- `MarshalJSON`'s result is validated and formatted as stdlib json/v2
  does, then colored by the color pass. It is opaque bytes, so it gets the
  plain colors.
- `MarshalText`/`AppendText` results are written as a JSON string in
  `Colors.TextMarshaler`.
- Which method a type gets, and with which receiver, follows stdlib
  json/v2's rules.

**`MarshalJSONTo` goes through a bridge**, because the method must be
handed a stdlib encoder (constraint 1):

1. Take a pooled stdlib `*jsontext.Encoder` writing to a pooled buffer.
   Give it the caller's options, plus `WithIndent` and `WithIndentPrefix`
   for the current depth (constraint 7) when indenting, plus the hidden
   function of section 6.7.
2. Have stdlib call the method with that encoder.
3. Color the buffered output with the color pass and append it.

The bridge must give the result stdlib gives in the cases where a
separate encoder alone would not (constraint 14). How is left to the
builder.

- **Nesting depth,** which counts from the enclosing document. The v1
  bridge handles this (section 3).
- **A method under a field with the `string` option.** The v1 bridge
  captures and applies stdlib's field options (section 3). Use that
  technique as the starting point and check both v2 defaults and
  `DefaultOptionsV1()` against stdlib.
- **A method in map-key position,** whose output must be a string. This
  is new: under v1's rules a `MarshalJSONTo` method is never used for a
  key.

Differences from stdlib that are accepted, all visible only from inside a
`MarshalJSONTo` method (section 6.12):

- `StackPointer`, `StackDepth` and `OutputOffset` describe the bridge
  encoder, not the enclosing document, as in v1 today.
- `enc.Options()` shows the indent prefix and the hidden function.
- The method's output is buffered whole before it is written. Memory is
  bounded by the largest single such value, not by the document.

### 6.6 `MarshalEncode(enc, v, opts...)`

The caller owns `enc`, a stdlib encoder, so the output is plain JSON
(constraint 2). `jsoncolor/v2` forwards the call to stdlib. Writing the
engine's bytes into `enc` with `WriteValue` is not equivalent: on an
encoder with `ReorderRawObjects` or `CanonicalizeRawInts` it changes the
output (tested).

Colors, if wanted, come from a color writer under `enc`, if one is
exported (section 6.3, option A), at the speed of approach C in section 5.

### 6.7 The color pass, and recovering type-aware colors

**The pass** is an `io.Writer` wrapping another writer, which colors valid
JSON as it passes through. Its input here is always produced by stdlib, so
it is always valid JSON.

The engine already has the buffered form of this: `appendRawMessageTokens`
(section 3) indents and colors a complete piece of JSON text, and the v1
bridge uses it. The pass is its streaming counterpart, needed where stdlib
writes a whole call's output (`WithMarshalers`). Whether the v2 bridge
uses the existing function or the new pass is left to the builder; given
the same text, the two must write the same colored bytes.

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
- **Plain colors:** `Key`, `String`, `Number`, `Bool`, `Null`, and
  punctuation per `Colors`, with the same bytes the v1 encoder writes. A
  prototype produced output byte-identical to v1 jsoncolor's on two
  payloads.
- **Pre-colored input:** an unexported method lets the engine hand over
  bytes that are already colored, which pass through untouched.

**Recovering type-aware colors** (decided by the maintainer: keep it,
hardened). Where stdlib does the encoding (a `WithMarshalers` call, and
values a `MarshalJSONTo` method encodes with `json.MarshalEncode` on the
encoder it was given), the pass sees only JSON text. To recover `Time`,
`Bytes` and `TextMarshaler` colors, jsoncolor joins a hidden catch-all
marshal function in front of the caller's (constraint 13). For a value
whose Go type has a type-aware color, the function records a mark (the
output position and the color) and declines, so stdlib encodes the value
as usual. The pass then gives the token at a mark its color.

The plain recording of constraint 13 is not safe, so the rule is:
**a mark is applied only when it is verified; otherwise the token keeps
its plain color.** For v1-equivalent inputs covered by the type-aware
color gate, a dropped mark that loses an existing color fails the gate.
Token colors are appropriate for opaque output that v1 also colors by
token, such as JSON bytes returned by `MarshalJSON`. At least:

- **The right encoder.** The function records only when it is called with
  the encoder jsoncolor created for this route. Calls made on any other
  encoder are ignored.
- **The right token.** A mark is at a token boundary, and applies to the
  value token that starts there, after punctuation and white space only.
  A mark that falls inside a token is dropped.
- **Not a removed value.** The function sees every value, so when it is
  next called at a position at or before an earlier mark, the earlier
  mark's value was removed, and the mark is dropped.
- **The expected text.** Where jsoncolor can compute what the value should
  look like without calling user code (a time, a byte slice), the token's
  text must match.
- **Keys.** A mark recorded for a map key is used up by the key, which
  keeps `Key` color.
- **Strings only.** A mark colors a string token. If the caller's own
  function writes a time as a number, it gets `Number` color.
- **Once.** Marks at the same position count once.
- **As stdlib would treat it.** A type is marked as text only where
  stdlib, under the call's options, would use its text method.

The builder designs the exact protocol. The cases that broke the naive
version are in the gates (section 7).

What this costs, and what it cannot fix:

- On these routes stdlib loses three fast paths. The cost is recorded
  (section 8).
- The key-order case of constraint 13 remains: on these routes only, a
  sorted map with invalid UTF-8 in its string keys may come out in a
  different key order than plain stdlib gives, or fail with a different
  offset. It is a known exception (section 6.12).

### 6.8 Decoding

`Unmarshal`, `UnmarshalRead` and `UnmarshalDecode` forward to stdlib
json/v2. Colors exist only in output: a decoder's input is plain JSON, so
there is nothing jsoncolor-specific for a v2 decoder to do, stdlib's v2
decoder is the reference behavior, and forwarding makes exactness free.
jsoncolor's own v1 decoder is not used by `jsoncolor/v2`.

Colored JSON is not valid JSON and is not decodable: stdlib json/v2,
stdlib v1 and jsoncolor's v1 decoder all reject it at the first escape
code (tested). Reading colored output back is not part of this work, and
the maintainer does not want a reader that strips the codes.

### 6.9 Errors

Callers get the error stdlib would return: the same type, message and
exported fields, including `JSONPointer`, `ByteOffset` and `GoType`.

Because of constraint 12, **the engine never constructs a json/v2 error.**
It gets each one from stdlib. The v1 engine already does this in places,
and its techniques (section 3) are the starting point.

A user method is not called a second time to get an error. The one
exception is the one v1 already makes: when a `MarshalJSONTo` method's
output is nested too deeply, the method is called once more through
stdlib, to learn the offset stdlib reports.

The main technique: have stdlib encode the failing value alone, then set
the exported position fields to the position in the real document. In an
experiment this reproduced stdlib's error in 50 of 53 comparisons (a
`chan`, a `func`, a complex number, invalid UTF-8, NaN, infinity, a
duration, a `format` tag, hook errors, bad `MarshalJSON` output, a cycle),
the inner `SyntacticError` included.

Cases it does not cover, which need their own handling; the builder
designs each, and each is in the gates:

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

Differential tests compare errors within one process, since stdlib varies
one word of its messages per process.

### 6.10 Build constraints

`jsoncolor/v2` is tagged `//go:build goexperiment.jsonv2`, like
`jsonv2.go`. Under `GOEXPERIMENT=nojsonv2` the package has no files and
cannot be imported. `go.mod` already requires Go 1.27. The root package
must keep building and passing under `nojsonv2`, as it does today.

### 6.11 Go releases

`jsoncolor/v2` tracks a Go release, as the v1 package does (decided by the
maintainer). A later Go release may add an option, which the engine cannot
see (constraint 4); change a default; change the `format` values
(constraint 9); or retire the experiment's build tag.

- CI already tests the latest 1.27 patch release, and patch releases do
  change behavior: Go 1.27.5 changed three things in `encoding/json`
  ([#168](https://github.com/neilotoole/jsoncolor/pull/168)).
- CI gains a job that runs the correctness gates against Go's release
  candidates and tip.
- The option coverage test (section 7) fails as soon as stdlib has an
  option constructor the engine does not list.
- jsoncolor ships an update for each Go release.
- The package docs name the Go release it tracks, and say that an option
  newer than that is ignored until jsoncolor is updated.
- In one call, a newer option would be honored in the parts stdlib encodes
  (section 5's table) and ignored in the parts the engine encodes. The
  docs say so.

### 6.12 Known differences from stdlib json/v2

This is the complete list; goal 1 allows no others.

1. **Key order on stdlib-encoded routes.** In a `WithMarshalers` call, or
   in values a `MarshalJSONTo` method encodes with `json.MarshalEncode`, a
   sorted map with invalid UTF-8 in its string keys may differ in key
   order, or in the offset of the error (section 6.7).
2. **Inside a `MarshalJSONTo` method:** `StackPointer`, `StackDepth` and
   `OutputOffset` are those of a separate encoder; `enc.Options()` shows
   an indent prefix and a marshal function stdlib would not; and the
   method's output is buffered, not streamed (section 6.5).
3. **After a failure,** the output already written is a prefix of what
   stdlib would have produced, but may be a different length (section
   6.4).
4. **A newer Go's options** are ignored by the engine until jsoncolor is
   updated (section 6.11).
5. **`GOEXPERIMENT=nojsonv2`:** the package does not exist (section 6.10).

## 7. Correctness gates

1. **Differential test against stdlib json/v2.** For every test input and
   option set, with colors on and off, compact and indented:
   - output with colors stripped equals stdlib's bytes. For a map with
     several keys and no `Deterministic` (constraint 15), the comparison
     is made with `Deterministic` on, or on decoded values;
   - errors are equal, compared in the same process;
   - after a failure, what was written is a prefix of the output up to
     the failure.
2. **stdlib's own v2 tests, ported**, in the way `internal/golangtest`
   already ports stdlib's v1 tests: Go's files, run through a shim, with
   each change marked, and a known-differences list that fails when an
   entry passes or matches nothing (section 3).
   - `encoding/json/v2/arshal_test.go` is about 10k lines of table-driven
     cases, but it is inside stdlib's package and uses five internal
     packages, so it cannot be copied whole. Each case is ported, or
     listed as not portable with the reason, or listed as a known
     difference.
   - The known-differences list contains only section 6.12's items before
     promotion.
   - `v2_diff_test.go`, already in the repo, gets a second run with
     `jsoncolor/v2` as its "v2" package. It has a test for each behavior
     that differs between v1 and v2.
3. **Fuzzing** the differential test over values and option combinations,
   and the color pass over arbitrary chunk boundaries. However the input
   is split: stripping the escape codes gives back the input; each
   character has the color it has when the input is written in one piece;
   and every chunk of output ends with color reset. A short run in CI, and
   a long run before promotion.
4. **API surface test.** Every exported identifier of `encoding/json/v2`
   exists in `jsoncolor/v2` with an identical type, checked at compile
   time or with `go/types`, so a new Go release that adds API fails CI.
   Once section 6.3 is decided, it also checks that nothing else is
   exported beyond what that decision adds.
5. **Option coverage test.** Every `Options` constructor in
   `encoding/json/v2`, `encoding/json/jsontext` and `encoding/json` is
   listed as implemented by the engine, as not affecting marshaling, or as
   the `WithMarshalers` route. An unlisted constructor fails the test. The
   `format` opt-in, which is not a constructor in those packages, is
   listed by hand, with a test per format value.
6. **Hook tests** for section 6.5: precedence, receivers, nil pointers,
   indentation at depth; a method under a `string` field, at a depth near
   the limit, and in map-key position; error paths.
7. **Error tests** for section 6.9: the 53 comparisons of the experiment,
   and each case the main technique does not cover.
8. **Streaming tests.** For a value far larger than the flush threshold,
   including a sorted map: `jsoncolor/v2` makes many bounded writes, and
   on a failure near the end has written a prefix of the output. The v1
   package makes one write, and none on failure, as in constraint 6.
9. **Type-aware color parity with v1.** Run equivalent values and palettes
   through v1 and the supported colored v2 encoding path. Compare the
   colors of a `time.Time` and its matching RFC 3339 string, a byte slice
   and its matching base64 string, and a text-marshaled value and its
   matching string. Check both distinct palette entries and v1's behavior
   with entries unset. An unset `Time` or `Bytes` leaves the token plain.
   An unset `TextMarshaler` falls back to `String`.
   - Engine route: `Time`, `Bytes` and `TextMarshaler` colors, with and
     without each format value.
   - Recovery routes: the cases that broke the naive version must never
     show a wrong color: an empty `omitempty` field before another field;
     an empty object before strings in an array; keys of time and text
     types, sorted and not; a method that makes its own encoder from the
     options it was given; a pointer-receiver text method under the legacy
     options.
   - Where v1 provides a type-aware color for the same value, both routes
     preserve that color. Recovery applies a type-aware color only when
     it can verify the mark (section 6.7).
10. **v1 is unchanged.** The root package's existing tests and
    `internal/golangtest`, with its empty known-differences list, pass
    untouched, under the default build and under `nojsonv2`. The root
    package's exported API is the same.

## 8. Performance gates

Benchmarks are compared with benchstat, in interleaved rounds.

**Payloads:** the three of section 5 (structs, `map[string]any`, typed
rows), plus values with `MarshalJSON`, `MarshalJSONTo` and text methods,
which section 5 lacked and the repo's benchmarks now have (section 3).
Each compact and indented, colored and plain.

**Gates:**

- **v1 does not slow down.** The root package is compared with a pinned
  base, the v0.11.0 tag, not with a moving `origin/master` (the script's
  default), so small regressions cannot add up unseen:
  `scripts/benchcmp.sh -b v0.11.0 -s short` for each engine change, and
  `-s long` before promotion. Proposed threshold: no statistically
  significant slowdown above 2% on any benchmark of the suite.
- **`jsoncolor/v2` keeps up with v1.** Compared on the same data with the
  options that make the two behave alike (`DefaultOptionsV1()`), it is
  within 5% of the root package. Proposed threshold.
- The `map[string]any` path is watched in particular: it has no headroom
  over stdlib today.

**Recorded, not gated:** `jsoncolor/v2` with its own defaults; calls with
`WithMarshalers`; `MarshalEncode`; values with `MarshalJSONTo`.

`scripts/benchcmp.sh` builds only the root package and compares the same
benchmarks across two revisions, so the `jsoncolor/v2`-against-v1
comparison, which is two packages at one revision, needs a harness of its
own. The throwaway harness used for section 5 lives in a session scratch
directory and will not survive.

## 9. Where the work lives, phasing and release

Decided by the maintainer:

- The work lands on `master`, in small pull requests, with the package at
  `jsoncolor/internal/v2` until it is complete. Engine changes are
  benchstat-checked as they land, so v1 fixes and v2 work do not drift
  apart.
- Releases of the root package do not wait for this work. The Go 1.27
  work shipped without it, as v0.11.0. A later release may be tagged
  while the engine is partly generalized; gate 10 and the v1 performance
  gate hold on every pull request, so that is safe.
- When every gate in sections 7 and 8 passes, the package moves to
  `jsoncolor/v2` and goes out in the next minor release. The version
  number and the release itself are the maintainer's, as `AGENTS.md`
  says.

Repository conventions that apply:

- [#82](https://github.com/neilotoole/jsoncolor/issues/82) is the tracking issue. Each pull request adds its bullet
  to `CHANGELOG.md` under the `## [Unreleased]` heading and references an
  issue or pull request, as `CONTRIBUTING.md` and `AGENTS.md` require.
  While the package is internal, the bullets describe engine changes that
  do not alter v1's behavior.
- Every pull request keeps the `nojsonv2` CI job green.

Suggested order, which the builder may change:

1. **Groundwork:** the comparison harness for the two packages; the CI
   job for release candidates and tip; the constraints of section 4
   checked again on the latest Go patch release.
2. **Three spikes, thrown away afterwards.** Start with streaming inside
   the engine. Encode a large slice through an internal writer entry
   point and measure the peak size of the output buffer as the slice
   grows. Compare the output with stdlib after stripping colors. Force an
   encode failure after a flush and check that v2 has written a valid
   prefix of the expected bytes and that v1 writes nothing on failure.
   Run `scripts/benchcmp.sh -b <pre-spike-commit> -s short` to isolate the
   change's cost to v1. Then try obtaining stdlib errors in the hard cases
   of section 6.9 and test the hardened color recovery of section 6.7,
   including inside a `MarshalJSONTo` method.
3. **The color pass**, with its fuzz test.
4. **The skeleton:** `internal/v2` with the full API surface; decode
   forwarded; the engine reachable with a flag set; the error mechanism;
   the differential harness and the ported stdlib tests running against a
   known-differences list.
5. **v2 semantics,** option by option, shrinking the list; then the
   `format` values.
6. **Hooks,** and the `WithMarshalers` route with color recovery.
7. **Streaming.**
8. **Promotion** to `jsoncolor/v2`, once section 6.3 is decided.

## 10. Decisions, and what is still open

**Decided by the maintainer**

1. **Package path.** The v2 API is `github.com/neilotoole/jsoncolor/v2`, a
   plain directory in the one module. jsoncolor never releases a module
   major version 2 (section 6.1).
2. **No `jsoncolor/jsontext` package** (section 6.1).
3. **Engine only.** No general fallback to stdlib; the engine implements
   json/v2 completely before the package is public (sections 5, 6.4).
4. **A call with `WithMarshalers` is encoded by stdlib** and colored by
   the color pass (section 6.4).
5. **`jsoncolor/v2` streams inside a value**, as stdlib json/v2 does. The
   v1 package keeps buffering, as stdlib v1 does; that is correct and is
   not changed (section 6.4, constraint 6).
6. **Type-aware colors preserve v1 behavior on the supported colored
   encoding path.** Where stdlib does the encoding, apply recovery marks
   only when verified. The key-order difference this causes is accepted
   and documented (sections 6.7, 6.12).
7. **Go releases are tracked as v1 tracks them**, with CI against release
   candidates and tip. No fallback and no build failure on a newer
   toolchain (section 6.11).
8. **Built on `master` under `internal/`, then promoted.** Releases of the
   root package do not wait; v0.11.0 has already shipped without it
   (section 9).
9. **No reader that strips color codes** (section 6.8).
10. **The `format` tag is implemented in the engine**, every value of Go
    1.27, and a formatted value keeps its type's color. New colors per
    format or per type are left for later (section 6.4).

**Still open**

- **How colors are requested** (section 6.3): A, a color writer; B1, a
  configured value; B2, a v1-style `Encoder` in `jsoncolor/v2`; D, an
  option; C, a combination. The Option C preview exports a color
  marshaler (B1) and the token color writer (A) from `jsoncolor/v2`. The
  release choice must be settled before promotion.

## 11. Left to the builder

- The shape of the internal package through which `jsoncolor/v2` reaches
  the engine (section 6.1).
- Where the v2 flags live. The flags word is nearly full (section 6.1),
  and the encoder is kept at three words because it is passed by value to
  every codec function.
- Whether the codec cache is keyed by type and flag set, or flags are
  tested at run time; decided by benchstat. The root package constructs
  v1's error types and must build under `nojsonv2`, which bears on how
  much of a codec the two APIs can share.
- The flush threshold, and how each codec that goes back into the buffer
  is made safe (section 6.4).
- How the bridge reproduces stdlib under a `string` field, at depth, and
  in key position (section 6.5).
- The exact mark protocol (section 6.7), within the rule that a mark is
  applied only when verified.
- The handling of each hard error case (section 6.9).
- Streaming a `MarshalJSONTo` method's output through, in place of
  buffering it, if benchmarks or memory justify it.
- Which bytes of an array-formatted byte slice take `Bytes` color.
- The internal package split, file layout, and names not fixed above.
- How the stdlib tests are ported and kept in step with new Go releases,
  and the fuzzing corpus and durations.
- The order in which options and format values are implemented.

## 12. Calls made by the author

Decisions in this document that the maintainer did not make explicitly,
listed so they can be checked:

- One engine, generalized, with no fork, and it stays in the root package
  (sections 2, 6.1).
- The v2 flags are internal and not reachable from the v1 API (section
  6.1).
- stdlib types in every public signature that stdlib defines (section
  6.2).
- Decoding forwards to stdlib (section 6.8).
- `MarshalEncode` forwards to stdlib, so it is always plain (section
  6.6).
- `MarshalJSON` and the text methods are called directly, as in v1; only
  `MarshalJSONTo` goes through the bridge (section 6.5).
- The three accepted differences inside a `MarshalJSONTo` method, the
  gap v1 already has among them (sections 6.5, 6.12).
- The bridge must match stdlib under a `string` field, at depth and in
  key position; these are requirements, not accepted differences (section
  6.5).
- The engine never constructs json/v2 errors; it obtains them from stdlib
  and sets their exported position fields. A user method is called a
  second time only where v1 already does so (section 6.9).
- The color pass closes and reopens a token at chunk ends; no `Close`
  (section 6.7).
- The verification rules for marks, including that a mark colors a
  string token only. The v1 parity gate governs fallback to token colors
  (sections 6.7 and 7).
- Which Go types get type-aware colors on the recovery routes: times,
  byte slices, and types stdlib would encode by their text method (section
  6.7).
- On the engine route, a formatted time or byte slice takes its type's
  color even when it is written as a number or an array (section 6.4).
- After a failure, the length of the output already written need not
  match stdlib's (section 6.4).
- The legacy options of `encoding/json` are implemented in `jsoncolor/v2`
  too (section 6.4).
- `jsoncolor/v2` does not exist under `GOEXPERIMENT=nojsonv2`, though the
  root package supports that mode (section 6.10).
- Indentation is only `jsontext.WithIndent`, under every option of section
  6.3.
- The gate basis: the ported stdlib tests, the payloads, v0.11.0 as the
  pinned benchmark base, and the 2% and 5% thresholds (sections 7, 8).
- Costs that are recorded and not gated: `WithMarshalers` calls,
  `MarshalEncode`, and `MarshalJSONTo` values (section 8).
- [#82](https://github.com/neilotoole/jsoncolor/issues/82) as the tracking issue, and a changelog bullet per pull
  request (section 9).
- The suggested order of work, with three spikes first (section 9).
- The Go package name in `v2/` is `json` (section 6.1).
