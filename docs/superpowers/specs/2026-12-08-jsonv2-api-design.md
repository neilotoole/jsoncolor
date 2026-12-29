# jsoncolor/v2 design

- **Status:** draft for review
- **Decided:** colors are an option (Option D), on 2026-12-12
- **Built so far:** the Option D entry points, on the shared `colors`
  palette, and a buffered color pass; the streaming engine is next
- **Tracking issue:** [#82](https://github.com/neilotoole/jsoncolor/issues/82)
- **Companion:** [evidence and notes for the builder][evidence]

## Summary

`jsoncolor/v2` is a drop-in replacement for `encoding/json/v2` that
colors its output. It lives in the same module as `jsoncolor`.

```go
err := jsoncolor2.MarshalWrite(os.Stdout, v,
	jsontext.WithIndent("  "), jsoncolor2.WithPalette(jsoncolor2.DefaultPalette()))
```

- **Colors are an option.** Some colors depend on a value's Go type. Only
  an option keeps every json/v2 signature and lets `jsoncolor` see the
  Go values.
- **One engine, one palette.** The existing encoder gains json/v2
  semantics and streaming. Stdlib does only what only it can. The root
  package and `jsoncolor/v2` share the palette type.
- **Stdlib's option helpers.** Joined palettes work once the
  [proposed stdlib change][proposal] lands. Until then, callers pass the
  palette directly.
- **Release bar:** 11 correctness gates and 2 performance gates.
- **Feedback wanted** on the [open decisions](#62-for-review).

Code in this document uses these import aliases:

| Alias | Package |
|---|---|
| `jsoncolor2` | `github.com/neilotoole/jsoncolor/v2` |
| `jsoncolor` | `github.com/neilotoole/jsoncolor` |
| `stdjson2` | `encoding/json/v2` |
| `stdjson` | `encoding/json` |

The shared palette package, `github.com/neilotoole/jsoncolor/colors`, is
imported as `colors`.

## 1. Background

### 1.1. jsoncolor today

- **Release.** v0.11.1 tracks `encoding/json` as of Go 1.27. `master`,
  for v0.12.0 (unreleased), requires `encoding/json/v2`
  (`GOEXPERIMENT=nojsonv2` is no longer supported).
- **Palette.** On `master`, a `*colors.Palette` (aliased as
  `jsoncolor.Palette`), set with `Encoder.SetPalette`. Each
  `colors.Color` holds what is written before a token and after it. Most
  colors follow the JSON token. `Time`, `Bytes` and `TextMarshaler`
  follow the Go type. [Shared colors design][shared]
- **Engine.** A fork of `segmentio/encoding/json`, with colors written
  inline. With colors on, it matches or beats plain stdlib json/v2.
  [Details][existing]

### 1.2. encoding/json/v2

- **No `Encoder` type.** Values are encoded by functions: `Marshal`,
  `MarshalWrite` and `MarshalEncode`.
- **Per-call options.** All configuration is variadic `stdjson2.Options`.
  The interface is sealed, and stdlib panics on an option type it does
  not know ([constraint 3][c3]).
- **Hooks take stdlib's encoder.** A `MarshalJSONTo` method must be
  handed stdlib's `*jsontext.Encoder` ([constraint 1][c1]).

### 1.3. Goals

In priority order: correctness, then speed, then brevity of code.

1. **Drop-in.** Swap the import and keep the behavior. With colors
   stripped, output and errors are stdlib's, apart from the
   [known differences](#3-compatibility-with-stdlib).
2. **Stdlib's types keep working.** `MarshalJSONTo` methods and
   `MarshalToFunc` functions need no `jsoncolor` import.
3. **v1 color parity,** type-based colors included.
4. **Streaming** within a value, as stdlib json/v2 does. The v1 package
   keeps buffering, as stdlib v1 does.
5. **Speed.** Colored `jsoncolor/v2` is about as fast as v1. The v1
   package does not get slower.

<a id="how-colors-are-requested-an-option"></a>

## 2. API

### 2.1. Import

Callers swap one import and keep stdlib's `jsontext`. Unqualified names
in this section are `jsoncolor2`'s.

```go
import (
	"encoding/json/jsontext"                        // unchanged
	jsoncolor2 "github.com/neilotoole/jsoncolor/v2" // was "encoding/json/v2"
)
```

Every exported identifier of `encoding/json/v2` is re-exported with the
same signature. Types are aliases, variables are stdlib's values, and
option constructors forward to stdlib. Values pass freely between the
two packages.

### 2.2. Additions

Four identifiers are added. The palette types are the shared `colors`
package's, as in the root package:

```go
type Color = colors.Color
type Palette = colors.Palette

func DefaultPalette() *Palette                   // a new palette with v1's colors
func WithPalette(p *Palette) Options { return p } // the palette is the option
```

For `*Palette` to be an option, `colors.Palette` gains an embedded
`Options`, through an unexported alias so it isn't an exported field:

```go
package colors

type options = stdjson2.Options

type Palette struct {
	Null, Bool, Number, String, Key, Bytes, Time       Color
	Punc, Brackets, Braces, Comma, Colon, TextMarshaler Color
	options // always nil
}
```

Colors are built with `colors.SGR` or `colors.Raw`; `jsoncolor/v2`, like
the root package, has no wrappers for them. One palette works in both
packages without conversion.

The fields and fallbacks are the root package's:

| Unset field | Falls back to |
|---|---|
| `Time`, `Bytes` | plain |
| `TextMarshaler` | `String` |
| `Brackets`, `Braces`, `Comma`, `Colon` | `Punc` |

New fields, such as `Duration`, can come later.

### 2.3. Palette rules

- **`*Palette` is the option.** It embeds stdlib's `Options` through an
  unexported alias, which satisfies the sealed interface.
- **The pointer is kept,** as v1's `SetPalette` keeps it. `jsoncolor`
  never writes to a palette. Callers must not change one during a call
  that uses it.
- **A `Palette` value is an option too,** since the embedded `Options`
  is promoted to it. It acts as a pointer to a copy.
- **The last setting wins,** whether direct or joined. `WithPalette(nil)`
  turns colors off.
- **Plain by default.** A nil `Options` argument is skipped. No palette,
  or an empty one, gives plain JSON.
- **Only `Marshal` and `MarshalWrite` color.** `MarshalEncode` writes to
  the caller's encoder, which accepts only valid JSON
  ([constraint 2][c2]). Decoding forwards to stdlib.
- **Stdlib never sees a direct palette.** Every entry point removes it
  before calling stdlib.
- **Hooks never see an active palette.** A joined palette is masked by
  appending `WithPalette(nil)`.

### 2.4. Joined palettes

`jsoncolor/v2` also reads a palette from a joined list, with
`stdjson2.GetOption(opts, jsoncolor2.WithPalette)`. Stock Go 1.27 panics
on that.

`jsoncolor/v2` checks once whether the toolchain keeps unknown options,
and enables the lookup if it does. It does not work around the panic.

| Call | Stock Go 1.27 | With the stdlib change |
|---|---|---|
| `jsoncolor2.Marshal(v, opts, jsoncolor2.WithPalette(p))` | colored | colored |
| `jsoncolor2.JoinOptions(opts, jsoncolor2.WithPalette(p))` | panics | keeps the palette |
| `jsoncolor2.Marshal(v, joined)` | (no such list) | colored |
| `stdjson2.Marshal(v, jsoncolor2.WithPalette(p))` | panics | plain JSON |
| `jsoncolor2.GetOption(opts, jsoncolor2.WithPalette)` | panics | the palette, and whether it was set |

### 2.5. Examples

Customize a palette. Both packages accept the same options, but only
`jsoncolor2` colors:

```go
palette := jsoncolor2.DefaultPalette()
palette.Number = colors.SGR(35) // magenta
colored, err := jsoncolor2.Marshal(report, jsoncolor2.WithPalette(palette))
plain, err := stdjson2.Marshal(report, jsoncolor2.WithPalette(palette))
```

`stdjson2.Marshal` ignores the palette and returns plain JSON. Stdlib's
encoder writes only valid JSON, so it can't color
([constraint 2][c2]). Ignoring the palette needs the stdlib change; on
stock Go 1.27, stdlib panics on it.

Share one layout between plain and colored output. This works on stock
Go:

```go
var layout = jsoncolor2.JoinOptions(jsontext.WithIndent("  "), jsoncolor2.Deterministic(true))

func writeReport(w io.Writer, report any, useColor bool) error {
	var colorOpt jsoncolor2.Options // nil is skipped
	if useColor {
		colorOpt = jsoncolor2.WithPalette(jsoncolor2.DefaultPalette())
	}
	return jsoncolor2.MarshalWrite(w, report, layout, colorOpt)
}
```

Keep the palette in the layout. This needs the stdlib change; on stock
Go 1.27 the `JoinOptions` call panics:

```go
var terminal = jsoncolor2.JoinOptions(layout, jsoncolor2.WithPalette(jsoncolor2.DefaultPalette()))

jsoncolor2.MarshalWrite(os.Stdout, report, terminal) // colored
stdjson2.MarshalWrite(file, report, terminal)        // plain, from stdlib
```

### 2.6. Streams and writers

- **A stream of values:** call `MarshalWrite` once per value. Nothing
  carries over between calls.
- **Wrapped writers,** such as `bufio.Writer` or `io.MultiWriter`, change
  nothing. The palette travels with the call.
- **Row-by-row output** through a `jsontext.Encoder` cannot be colored.

## 3. Compatibility with stdlib

With colors stripped, output bytes are stdlib's. Errors have stdlib's
type, message and exported fields. These are the only differences:

1. **An empty `[]byte` field with `omitempty`, and the `string` option or
   a `format` that a byte slice doesn't take,** in a colored call with
   type colors on a stdlib route
   ([4.4](#44-type-aware-colors-on-stdlib-routes)). It fails, as it does
   when it isn't empty, where stdlib omits it without marshaling it.
   In such calls, a `float64` key in a map with interface keys, as in
   `map[any]string{1.5: "x"}`, is written as a name, as stdlib writes a
   key of a map with `float64` keys. Stdlib rejects it there, on a fast
   path for interface values that the functions for `float64` and `bool`
   turn off.
2. **Inside a `MarshalJSONTo` method** ([4.3](#43-encoding-behavior)):
   - `StackPointer`, `StackDepth` and `OutputOffset` describe a separate
     encoder.
   - `enc.Options()` shows an indent prefix, and in a colored call the
     hidden marshal functions. A caller's marshal function sees those
     too.
   - The method's output is buffered, not streamed.
3. **After a failure,** the output written is a prefix of stdlib's, but
   may differ in length. The preview's color pass buffers the value, so
   until the engine streams, a colored `MarshalWrite` writes nothing on
   failure. Where stdlib would have written part of the value to a writer
   that fails, the preview returns the encoding error, not the write
   error. Gate 8 checks that the engine fixes this.
4. **Newer options** than the tracked Go release are ignored by the
   engine until `jsoncolor` is updated ([5.3](#53-delivery-and-go-releases)).

## 4. Engine

### 4.1. One shared engine

- **Shared.** The root package's `codec.go` and `encode.go` are
  extended. Both APIs run the same engine with different flags.
- **Reached internally.** The root package registers entry points in an
  internal package that `jsoncolor/v2` calls.
- **Private flags.** The v2 flags are not reachable from the v1 API.

### 4.2. Where stdlib encodes

| Operation | Why stdlib | Colors |
|---|---|---|
| A call with `WithMarshalers` | `*Marshalers` is opaque ([constraint 5][c5]) | color pass, with recovery |
| A `MarshalJSONTo` method | it needs stdlib's encoder ([constraint 1][c1]) | bridge, with recovery |
| `MarshalEncode` | the encoder is the caller's ([constraint 2][c2]) | none |
| Creating error values | only stdlib can ([constraint 12][c12]) | n/a |

The engine encodes everything else. There is no general fallback to
stdlib.

### 4.3. Encoding behavior

**Options**

- Every constructor that affects marshaling is implemented before
  release. That covers `encoding/json/v2`, `jsontext`, and the legacy
  options of `encoding/json` ([constraint 4][c4]).
- v2's defaults apply. Invalid UTF-8 and duplicate names are errors, map
  keys are unsorted unless `Deterministic`, and HTML is not escaped.

**The `format` tag**

- Every Go 1.27 value is implemented, behind stdlib's opt-in
  ([constraint 9][c9]).
- A formatted value keeps its type's color. A time written as a Unix
  number gets `Time` color.

**Streaming**

- Container codecs flush once the buffer passes a threshold, where no
  enclosing codec needs earlier bytes.
- A sorted map streams after its keys are sorted.
- The v1 package leaves this off. It writes once, and nothing on
  failure.
- Error offsets count plain bytes across flushes.

**Hooks**

- `MarshalJSON` and the text methods are called directly, as today.
- `MarshalJSON` output is validated and formatted as stdlib does, then
  gets token colors. Text output gets `TextMarshaler` color.
- `MarshalJSONTo` runs through a bridge: a pooled stdlib encoder, set to
  the current indentation.
- The bridge matches stdlib under a `,string` field, at depth, and as a
  map key ([constraint 14][c14]).

### 4.4. Type-aware colors on stdlib routes

Where stdlib encodes, `jsoncolor` sees only JSON text. It recovers the
`Time`, `Bytes` and `TextMarshaler` colors, and the `Number` and `Bool`
colors of a number or bool quoted by a field's `string` option or by
`StringifyNumbers`, like this:

- **How.** Hidden marshal functions record where each such value starts,
  then decline, so stdlib encodes the value as usual. They go after the
  caller's, so the caller's take precedence.
- **Specific types.** There is a function for each of `time.Time`, the
  two text interfaces, `[]byte`, the built-in number types, `bool`,
  `json.Number` and `time.Duration`. A function that matched every type
  would make stdlib marshal every empty `omitempty` field that it
  otherwise omits unseen, which fails or keeps the field under the
  `string` and `format` options ([constraint 13][c13]). These types have
  methods or encoders of their own, which stdlib marshals anyway, or are
  never empty, apart from `[]byte`: hence known difference 1.
- **Stdlib's encoder.** Stdlib is given a value of jsoncolor's own type,
  whose `MarshalJSONTo` method encodes the caller's value with
  `MarshalEncode` on the encoder it is given. So the functions know
  stdlib's encoder before any user code runs, and ignore any other.
  `MarshalEncode` there behaves as `MarshalWrite` would, errors included.
- **Only when needed.** The functions are joined only when a type color
  differs from `String`, which the token gets anyway. An unset `Time` or
  `Bytes` means plain, so it differs whenever `String` is set. The number
  and bool functions are joined only when `Number` or `Bool` differs from
  `String` and a number may be quoted: under `StringifyNumbers`, with a
  caller's marshal functions, or where the value's type can reach a field
  with the `string` option, an interface, or a `MarshalJSONTo` method.
- **Dropped values.** `omitempty` encodes a value with a method, or a byte
  slice, then drops it if it is empty. Output only grows, so a new mark
  clears any mark at or past its offset. A mark also records its depth
  and the length of its container. A text method's, time's or byte
  slice's mark on an object member records its path too, so that the
  member written next at the same offset doesn't take it. Paths are
  recorded only while their total size stays within eight times the
  output so far, plus 64 KB, as a path takes time in proportion to its
  size. Past that, such a value gets no mark, and so its token color: it
  may lose its type color, but never gives it to another value. A quoted
  number or bool is never empty, so is never dropped.
- **Formats.** A time or byte slice is checked against its default text,
  so a format that keeps that text keeps the type color. Stdlib ignores a
  format for a value with a text method.
- **Legacy method rules.** Under `CallMethodsWithLegacySemantics`, stdlib
  skips a pointer-receiver text method on an unaddressable value. Telling
  which would mean calling user code that stdlib may not, so a value with
  a text method on its pointer only keeps the `String` color there.
- **User code is never called** by the hidden functions, so it can't
  change what stdlib encodes.
- **Only when verified.** A mark colors a string token only after its
  [checks][marks] pass. Otherwise the token keeps its plain color.
- **Costs.** Stdlib marshals an empty `omitempty` byte slice rather than
  skip it, and loses its fast path for interface values. The marks cost
  time in proportion to the values they mark and the output.
- **Known limits.** These lose a type color, so the token gets `String`:
  - a number or bool of a named type, such as `type ID int64`, quoted by
    a field's `string` option or by `StringifyNumbers`;
  - a byte array, a named byte slice, and under
    `FormatBytesWithLegacySemantics` a slice of a named byte type;
  - a time or byte slice with a format that changes its text;
  - a text value, time or byte slice in an object, once the paths
    recorded are over budget, as in very large output with long names or
    deep nesting;
  - a JSON method that declines, after which stdlib uses the text method
    or base64;
  - under the legacy semantics, a pointer-receiver JSON method that
    stdlib skips;
  - a `MarshalJSONTo` method or a caller's marshal function that calls
    `MarshalEncode` with its own `WithMarshalers`, which replaces the
    hidden functions;
  - a text method that itself encodes on the same encoder, which clears
    the mark of the value it is producing.

  These can give a string a type color it shouldn't have:
  - a member that an embedded fallback writes in place of an empty
    `omitempty` field with the same name, which stdlib dropped: the
    fallback writes it with no marshal call to clear the field's mark;
  - a string written with no marshal call where a marked value failed,
    by a `MarshalJSONTo` method or a caller's marshal function that
    recovers from a failed `MarshalEncode` by writing a token itself.

  A quoted number's mark is applied only to a quoted number, and a time's
  or byte slice's only to its text.

### 4.5. Errors

- **From stdlib only.** The engine never constructs a json/v2 error.
- **Usual technique.** Stdlib encodes the failing value alone. The engine
  then sets the position fields.
- **No second calls.** A user method is not called again to get an
  error, except where v1 already does so: a `MarshalJSONTo` method whose
  output nests too deeply.

[Techniques and hard cases][errors]

### 4.6. Left to the builder

- The internal package's shape, file layout and names
- How a v2 palette reaches the engine
- Where the v2 flags live, and how codecs are cached
- The flush threshold
- How the bridge matches stdlib in its three hard cases
- The exact mark protocol
- Each hard error case
- Which bytes of an array-formatted byte slice take `Bytes` color
- How stdlib's tests are ported, and the order of work

Benchstat decides wherever speed is at stake. [Notes for the builder][notes]

## 5. Release criteria

### 5.1. Correctness gates

#### API and stdlib

1. **Differential test against stdlib json/v2.** Every input and option
   set, with colors on and off, compact and indented.
   - Stripped output equals stdlib's. For maps with several keys,
     compare with `Deterministic` on, or after decoding.
   - Random struct types, with fields empty or not, of types with and
     without methods, interfaces and pointers, and random `omitempty`,
     `omitzero`, `string` and `format` options, under random options and
     caller marshal functions.
   - Errors are equal, compared in one process.
   - After a failure, the output is a prefix of the full output.
2. **Stdlib's v2 tests, ported** as `internal/golangtest` ports v1's.
   - Each `arshal_test.go` case is ported, listed as not portable with a
     reason, or listed as a known difference.
   - Before release, the only known differences are those of
     [section 3](#3-compatibility-with-stdlib).
   - `v2_diff_test.go` also runs with `jsoncolor/v2` as its "v2".
3. **Fuzzing** the differential test, and the color pass over any chunk
   split.
   - Stripping colors gives back the input.
   - Each character keeps the color it has unsplit.
   - Every chunk ends with colors reset.
4. **API surface.** Every `encoding/json/v2` identifier exists with an
   identical type. Nothing else is exported but the four additions.
5. **Option coverage.** Every constructor in the three stdlib packages is
   listed as implemented, as not affecting marshaling, or as the
   `WithMarshalers` route. An unlisted one fails. The `format` opt-in has
   a test per value.

#### Encoding, colors and hooks

6. **Hooks.** Precedence, receivers, nil pointers, and indentation at
   depth. A method under a `,string` field, near the depth limit, and as
   a map key. Error paths.
7. **Errors.** The error experiment's 53 comparisons, plus each case its
   technique does not cover.
8. **Streaming,** for a value far larger than the flush threshold, a
   sorted map included.
   - `jsoncolor/v2` makes many bounded writes. A late failure leaves a
     prefix.
   - When a value fails after stdlib would have written part of it to a
     writer that fails, the write error is returned, as stdlib returns
     it.
   - The v1 package makes one write, and none on failure.
9. **Type-aware color parity with v1.**
   - The pairs: a `time.Time` and its RFC 3339 string; a byte slice and
     its base64 string; a text-marshaled value and its string; a number
     or bool quoted by the `string` option and the same text as a Go
     string.
   - The values the preview gives `String`
     ([4.4](#44-type-aware-colors-on-stdlib-routes)): a named number or
     bool type quoted by the `string` option, a byte array, and a named
     byte slice get their type colors.
   - Every route, with distinct palette entries, with entries unset, and
     with each `format` value.
   - On recovery routes, these never show a wrong color: an empty
     `omitempty` field before another field; an empty object before
     strings in an array; time and text keys, sorted and not; a method
     that builds its own encoder from its options; a pointer-receiver
     text method under the legacy options; an empty `omitempty` field
     with the `string` or `format` option, before an embedded fallback
     with the same name.
10. **The colors option.**
    - A direct palette works on every entry point and route, and keeps
      the layout.
    - The same layout without a palette stays plain.
    - `MarshalEncode` is plain, and decoding matches stdlib.
    - Hooks see no palette.
    - The last setting wins across direct and joined arguments.
      `WithPalette(nil)` clears it.
    - Where the toolchain keeps unknown options, the joined examples of
      [2.5](#25-examples) run too.

#### v1

11. **v1 is unchanged.** The root package's tests and
    `internal/golangtest` pass untouched, with its known-differences list
    still empty. The exported API is the same.

### 5.2. Performance gates

- **Method:** interleaved runs, compared with benchstat.
- **Payloads:** structs, `map[string]any`, typed rows, and values with
  `MarshalJSON`, `MarshalJSONTo` and text methods. Compact and indented,
  with and without color.
- **Watch `map[string]any`.** It has no margin over stdlib today.

| Gate | Comparison | Limit |
|---|---|---|
| v1 regression | root package against `master` before the change | no significant slowdown above 2% |
| v2 speed | `jsoncolor/v2` with `DefaultOptionsV1()` against the root package | within 5% |

Recorded, not gated: v2 defaults, `WithMarshalers`, `MarshalEncode` and
`MarshalJSONTo` values. [Benchmarks so far][bench]

### 5.3. Delivery and Go releases

**Landing the work**

- Small pull requests on `master`, directly in `v2/`.
- Benchstat on every engine change.
- A `CHANGELOG.md` bullet per pull request, referencing an issue or pull
  request.

**Releases**

- **Root releases do not wait.** Gate 11 and the v1 performance gate
  hold on every pull request.
- **A preview until the gates pass.** The package doc, the README and
  the user guide say so. The changelog mentions it only as coming.
- **The first v2 release** is a minor release once the gates pass, made
  as `AGENTS.md` describes.
- **Gate 10's joined cases do not block it** while no released Go keeps
  unknown options.

**Go releases**

- CI runs the gates on the latest 1.27 patch release, release
  candidates, and tip.
- The option coverage test fails on a new stdlib constructor.
- Each Go release gets a `jsoncolor` update. The package doc names the
  release it tracks.
- Until then, a newer option works where stdlib encodes
  ([4.2](#42-where-stdlib-encodes)) and is ignored elsewhere.

## 6. Decisions

### 6.1. Maintainer decisions

| # | Decision |
|---|---|
| 1 | The package is `github.com/neilotoole/jsoncolor/v2`: a plain `v2/` directory, package `json`. The module never releases major version 2. [Rationale][naming] |
| 2 | No `jsoncolor/jsontext` package. Callers use stdlib's. |
| 3 | Engine only. No general fallback to stdlib. |
| 4 | Stdlib encodes a call with `WithMarshalers`, and the color pass colors it. |
| 5 | `jsoncolor/v2` streams within a value. The v1 package keeps buffering. |
| 6 | Type colors on stdlib routes are recovered, with marks used only when verified. The key-order difference is accepted. |
| 7 | Go releases are tracked as v1 tracks them, with CI on release candidates and tip. |
| 8 | Build directly in `v2/` on `master`. |
| 9 | No reader that strips color codes. |
| 10 | The engine implements every Go 1.27 `format` value. A formatted value keeps its type's color. |
| 11 | Colors are requested with an option (Option D), `WithPalette`. (It was `WithColors` until 2026-12-28, renamed to match `Palette` and the root package's `SetPalette`.) [Alternatives][alternatives] |
| 12 | `JoinOptions` and `GetOption` are stdlib's. No workaround for stdlib's panic. The maintainer will ask the Go team to change it. |
| 13 | `jsoncolor/v2` uses the shared `colors.Palette` and `colors.Color`, and `*Palette` is the option. (On 2026-12-28 this replaced separate v2 types: the two packages will be used side by side.) [Shared colors decisions][shared-decisions] |
| 14 | Joined palettes are part of the initial work. |
| 15 | A number or bool quoted by a field's `string` option gets the `Number` or `Bool` color, as in v1. (Decided 2026-12-29.) |
| 16 | The preview recovers type colors with marshal functions for specific types only. A number or bool of a named type quoted by the `string` option, a byte array and a named byte slice may get `String` until the engine; gate 9 requires their type colors. (Decided 2026-12-29.) |

### 6.2. For review

Decisions this document makes that the maintainer has not:

| Decision | Why | See |
|---|---|---|
| Join the recovery functions only when a type color differs from `String`, or a number may be quoted and `Number` or `Bool` differs | Calls with token colors only match stdlib exactly | [4.4](#44-type-aware-colors-on-stdlib-routes) |
| A number quoted by `StringifyNumbers` gets `Number` color, as one quoted by the `string` option does (decision 15) | It is a Go number | [4.4](#44-type-aware-colors-on-stdlib-routes) |
| `v2/` is a preview until the gates pass | Root releases can be tagged meanwhile | [5.3](#53-delivery-and-go-releases) |
| `MarshalEncode` is plain, and no color writer is exported | The caller's encoder accepts only JSON | [2.3](#23-palette-rules) |
| The palette pointer is kept, not copied | As v1's `SetPalette` | [2.3](#23-palette-rules) |
| Marks color string tokens only | A time written as a number gets `Number` color | [4.4](#44-type-aware-colors-on-stdlib-routes) |
| A formatted value keeps its type's color, even as a number or array | Matches the type, not the form | [4.3](#43-encoding-behavior) |
| `jsoncolor2.Palette` and `jsoncolor2.Color` alias the `colors` types, and the constructor is `DefaultPalette` | As the root package, so most callers need one import | [2.2](#22-additions) |
| Gate 10's joined cases do not block the release | No released Go supports them yet | [5.3](#53-delivery-and-go-releases) |
| 2% and 5% thresholds, `master` before each change as the base | Tight enough to catch regressions. `master` is already slower than v0.11.1 for colored output ([shared colors decisions][shared-decisions]) | [5.2](#52-performance-gates) |

[evidence]: 2026-12-08-jsonv2-api-evidence.md
[shared]: 2026-12-28-shared-colors-design.md
[shared-decisions]: 2026-12-28-shared-colors-decisions.md#performance
[existing]: 2026-12-08-jsonv2-api-evidence.md#1-existing-package-and-baseline
[proposal]: 2026-12-12-jsonv2-color-api-retrospective.md#proposed-change-to-encodingjsonv2
[c1]: 2026-12-08-jsonv2-api-evidence.md#constraint-1
[c2]: 2026-12-08-jsonv2-api-evidence.md#constraint-2
[c3]: 2026-12-08-jsonv2-api-evidence.md#constraint-3
[c4]: 2026-12-08-jsonv2-api-evidence.md#constraint-4
[c5]: 2026-12-08-jsonv2-api-evidence.md#constraint-5
[c9]: 2026-12-08-jsonv2-api-evidence.md#constraint-9
[c12]: 2026-12-08-jsonv2-api-evidence.md#constraint-12
[c13]: 2026-12-08-jsonv2-api-evidence.md#constraint-13
[c14]: 2026-12-08-jsonv2-api-evidence.md#constraint-14
[marks]: 2026-12-08-jsonv2-api-evidence.md#74-verifying-recovery-marks
[errors]: 2026-12-08-jsonv2-api-evidence.md#75-errors
[notes]: 2026-12-08-jsonv2-api-evidence.md#7-notes-for-the-builder
[bench]: 2026-12-08-jsonv2-api-evidence.md#3-engine-alternatives-and-benchmarks
[alternatives]: 2026-12-08-jsonv2-api-evidence.md#4-color-api-alternatives-and-prototypes
[naming]: 2026-12-08-jsonv2-api-evidence.md#6-package-naming-and-layout-rationale
