# Changelog

History: this package started as an extract of [`sq`](https://github.com/neilotoole/sq)'s JSON
encoding package, which itself was a fork of the
[`segmentio/encoding`](https://github.com/segmentio/encoding) JSON encoding package. Note that the
original `sq` JSON encoder was forked from Segment's codebase at `v0.1.14`, so
the codebases have diverged significantly by now.

## [Unreleased](https://github.com/neilotoole/jsoncolor/compare/v0.10.1...HEAD)

jsoncolor now tracks Go 1.27's [`encoding/json`](https://pkg.go.dev/encoding/json), which is
backed by json/v2, and requires Go 1.27. Encoding, decoding and errors match its default
behavior, which jsoncolor keeps when built with `GOEXPERIMENT=nojsonv2`, apart from the
differences summarized under [Relationship to
`encoding/json`](README.md#relationship-to-encodingjson). Encoding speed is about the same as
in v0.10.1, and decoding costs a few nanoseconds more per call
([#126](https://github.com/neilotoole/jsoncolor/issues/126)). It includes the fixes released in
v0.10.2.

Some output and errors change. If your code compares output byte for byte, or checks error
types or messages, read the lists below.

### Added

- [#135](https://github.com/neilotoole/jsoncolor/issues/135):
  [`Decoder.Token`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Decoder.Token) and
  [`Decoder.More`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Decoder.More), for
  reading a stream token by token.
- [#88](https://github.com/neilotoole/jsoncolor/issues/88): The `omitzero` struct tag option.
- [#103](https://github.com/neilotoole/jsoncolor/issues/103): json/v2's `embed` struct tag
  option (with no name, it discards the field's other options), including a catch-all map or
  `RawMessage` field for members that match no other field.
- [#90](https://github.com/neilotoole/jsoncolor/issues/90): `encoding.TextAppender`, and
  json/v2's `MarshalJSONTo` and `UnmarshalJSONFrom` methods, which Go 1.27's `encoding/json`
  prefers to the others.
- [#90](https://github.com/neilotoole/jsoncolor/issues/90),
  [#107](https://github.com/neilotoole/jsoncolor/issues/107): Map keys of more types, as in Go
  1.27, including floats, interfaces and pointers. A byte slice that a pointer or interface
  key reaches is named in base64.

### Changed

- The minimum Go version is 1.27 (was 1.25). Dependencies are updated: `mattn/go-colorable`
  v0.1.16, `golang.org/x/sys` v0.50.0 and `golang.org/x/term` v0.48.0.
- [#98](https://github.com/neilotoole/jsoncolor/issues/98): jsoncolor behaves the same with
  `GOEXPERIMENT=nojsonv2`, except where the standard library's own types, and its `Compact` and
  `Indent`, differ in that mode, and in a few error messages, and CI tests both modes.
- [#116](https://github.com/neilotoole/jsoncolor/issues/116),
  [#128](https://github.com/neilotoole/jsoncolor/issues/128): A `*SyntaxError` has
  `encoding/json`'s message and `Offset`, and an `*UnmarshalTypeError` its `Value`, `Field`,
  `Struct`, `Offset` and `Type`. For `[1 x` decoded into an `any`, the error is `invalid
  character 'x' after array element` at offset 4, where it was `json: expected ',' after array
  element but found 'x': x` at offset 0.
- [#129](https://github.com/neilotoole/jsoncolor/issues/129): Decoding goes on past an error
  that doesn't stop it, such as a type mismatch or an unknown field, and returns the first one,
  unless a syntax or depth error stops it, as `encoding/json` does. Previously it stopped at
  the first error. jsoncolor isn't affected by CVE-2026-97050
  ([#167](https://github.com/neilotoole/jsoncolor/issues/167)).
- [#90](https://github.com/neilotoole/jsoncolor/issues/90): Marshaling methods are chosen as in
  `encoding/json`: the first of `MarshalJSONTo`, `MarshalJSON`, `AppendText` and `MarshalText`,
  including pointer-receiver methods on addressable values, and for an interface field, the
  methods of the value it holds. A `,string` field with a method is no longer quoted twice.
- [#90](https://github.com/neilotoole/jsoncolor/issues/90): Encoder output matches
  `encoding/json`:
  - Invalid UTF-8 is written as a raw U+FFFD, not `\ufffd`.
  - U+2028 and U+2029 in `MarshalJSON` output and `RawMessage` are always escaped.
  - Map keys with text methods are colored by `Colors.Key` and sorted by the names written.
    Keys of string kind are written as their string, without their methods, and an integer-kind
    key's `MarshalJSON` is no longer called. A key's method runs once per key.
  - `Append` copies a `RawMessage`, or `MarshalJSON` output, that lies in its buffer's spare
    capacity before writing it; previously it could come out corrupted. Other memory the value
    refers to still mustn't lie there.
  - A nil pointer `,string` field is written as `null`, not `"null"`.
- [#90](https://github.com/neilotoole/jsoncolor/issues/90): Encoding errors match
  `encoding/json`:
  - An error from `MarshalJSON`, `MarshalText` or `AppendText`, and invalid `MarshalJSON`
    output or `RawMessage`, is a `*MarshalerError`. `errors.ErrUnsupported` from such a method
    is replaced by `encoding/json`'s error for it.
  - `MarshalJSON` output and `RawMessage` must be exactly one JSON value, unless written with
    `TrustRawMessage`; whitespace around it is allowed.
  - An invalid `json.Number` fails with a `*MarshalerError`. Some, such as `"01"`, were written
    as is; others, such as `"1."`, failed with a `*SyntaxError`. An infinity's
    `*UnsupportedValueError` says `+Inf` or `-Inf`, and its `Value`, like NaN's, keeps the
    float's own type.
  - A `time.Time` that RFC 3339 can't represent, such as one in the year 10000, fails.
  - A map whose key type can't be a member name encodes as `null` when nil and `{}` when empty.
    Otherwise it fails with an `*UnsupportedTypeError` for a complex, chan or `unsafe.Pointer`
    key, and an `*UnsupportedValueError` for others; every such map was an
    `*UnsupportedTypeError`.
- [#104](https://github.com/neilotoole/jsoncolor/issues/104): A struct with a field tagged with
  a nonempty json/v2 `format` option, such as `json:"t,format:RFC3339"`, fails to encode unless
  the struct has its own marshaling method, and to decode from an object unless it has its own
  unmarshaling method, as in `encoding/json`, with an `*UnsupportedValueError` and an
  `*UnmarshalTypeError` that `errors.As` finds. Previously the option was ignored.
- Struct tags are parsed by json/v2's rules, so a name may hold more characters, and an option
  is recognized by its leading identifier (`omitempty ` with a trailing space counts).
  json/v2's `case:strict`, which v0.10.1 ignored, makes a field match only its exact name.
  Names already valid before are unaffected.
- Decoding matches `encoding/json`:
  - [#135](https://github.com/neilotoole/jsoncolor/issues/135): A `Decoder` treats an `io.EOF`
    from its reader as `encoding/json` does. After a complete value, other than a number that
    the `io.EOF` ends, it ends the stream: `Decode` returns `io.EOF` then and on every later
    call, where v0.10.1 read on past such an `io.EOF`, so a terminal was read past Ctrl-D.
    Within a value, as in `[1,` then `io.EOF` then `2]`, it may fail with
    `io.ErrUnexpectedEOF`.
  - [#109](https://github.com/neilotoole/jsoncolor/issues/109): `Decoder.InputOffset` is just
    past the last value, not past the whitespace after it.
  - [#108](https://github.com/neilotoole/jsoncolor/issues/108): A `time.Duration` decodes only
    from a number of nanoseconds, not from a string such as `"1s"`.
  - [#107](https://github.com/neilotoole/jsoncolor/issues/107): Numeric map keys without
    `UnmarshalText` are parsed as Go numbers, and an integer-kind key's `UnmarshalJSON` is no
    longer called. `null` decoded into a non-pointer value calls its pointer-receiver
    `UnmarshalJSON`. A short JSON array zeroes the rest of a Go array, and an empty one decoded
    into a slice gives a new slice with no capacity, which no longer shares the old backing
    array. An `any`, or a named empty interface such as `type Payload any`, holding a nil
    pointer is decoded into as if it were nil. A named empty interface holding a value that
    isn't a pointer is replaced, as an `any` is, where it was an `*UnmarshalTypeError`. An
    `any` holding a non-nil pointer keeps it when decoding fails, as an `any` holding any value
    does after a syntax error inside its value. A `json.Number` decodes from a string holding a
    number.
  - Several errors change type, as in `encoding/json`. A `*SyntaxError`: `{ 1` at the end of a
    `Decoder`'s input (was `io.ErrUnexpectedEOF`), `1.` decoded into an integer by `Unmarshal`,
    and `io.EOF` from `UnmarshalJSON` or `UnmarshalText`. An `*UnmarshalTypeError`: a map key
    that isn't a number of the key's type, a `,string` value that isn't a number, such as
    `"abc"` for an `int` field, and an interface with methods holding a nil pointer, decoded
    from anything but `null`. A `*time.ParseError`: a string that isn't a valid `time.Time`.
  - [#90](https://github.com/neilotoole/jsoncolor/issues/90): A `,string` field accepts what
    `encoding/json` accepts. Invalid base64 is an `*UnmarshalTypeError`. `Unmarshal` checks its
    target before its input.
  - When an element of a well-formed fixed-size array fails to decode, `Parse` returns the
    input after the array, not after the element.
- [#99](https://github.com/neilotoole/jsoncolor/issues/99),
  [#100](https://github.com/neilotoole/jsoncolor/issues/100),
  [#162](https://github.com/neilotoole/jsoncolor/issues/162): Encoding a value with a
  marshaling method, or a map outside the encoder's fast paths, allocates much less.
- Strings, numbers and `RawMessage` values that `ZeroCopy` leaves sharing the `Decoder`'s
  buffer are documented to be valid only until its next `Decode`, `Token` or `More`.
- The changelog moved from `README.md` to `CHANGELOG.md`, and the README's account of how
  jsoncolor differs from `encoding/json` is shortened.
- Benchmarks: added [`scripts/benchcmp.sh`](scripts/benchcmp.sh) to compare against a base
  revision (see [`CONTRIBUTING.md`](CONTRIBUTING.md)), and removed `BenchmarkTypeFieldsCache`,
  which slowed every benchmark after it.

### Fixed

- Crashes in encoding: a map with a NaN key of a float type that has `MarshalText`, or with
  pointer keys that have `MarshalText`; an array of one pointer-shaped element, such as
  `[1]*T`; a nil key in a map with interface keys.
- Crashes in encoding and decoding a type that refers to itself, such as `type Tree
  map[string]Tree`.
- Crashes in decoding: a map whose key type has `MarshalText` but not `UnmarshalText`; a slice
  of a byte type with a value-receiver `UnmarshalJSON` or `UnmarshalText`
  ([#119](https://github.com/neilotoole/jsoncolor/issues/119)).
- Stack overflows: a value, input, or checked `MarshalJSON` output or `RawMessage` nested more
  than 10,000 objects and arrays deep fails with `encoding/json`'s `*SyntaxError`, wrapped in a
  `*MarshalerError` when it comes from a method or `RawMessage`, and `Valid` returns false for
  such input. A cycle that jsoncolor finds fails with an `*UnsupportedValueError` whose `Value`
  is the value found again, as in Go 1.27.5
  ([#167](https://github.com/neilotoole/jsoncolor/issues/167)). A value that contains itself
  through pointers and interfaces alone, such as an `any` holding a pointer to itself, fails
  with that error at any depth, as in v0.10.2, and so does such a map key, where Go 1.27's
  default `encoding/json` overflows the stack unless it is past 1000 levels deep; at 8191
  pointers in a row that aren't a cycle, jsoncolor gives up with its own error.
- [#114](https://github.com/neilotoole/jsoncolor/issues/114): `Decoder.Decode` returns as soon
  as a value is complete, rather than waiting for more input from a pipe or network connection.
- [#152](https://github.com/neilotoole/jsoncolor/issues/152),
  [#156](https://github.com/neilotoole/jsoncolor/issues/156),
  [#157](https://github.com/neilotoole/jsoncolor/issues/157): Appending to a slice passed to
  `UnmarshalJSON` or `UnmarshalText`, a zero-copy `RawMessage`, or `Tokenizer.Value` no longer
  overwrites the input.
- [#125](https://github.com/neilotoole/jsoncolor/issues/125),
  [#139](https://github.com/neilotoole/jsoncolor/issues/139),
  [#154](https://github.com/neilotoole/jsoncolor/issues/154),
  [#158](https://github.com/neilotoole/jsoncolor/issues/158): An error from a value's
  unmarshaling method is returned as `encoding/json` returns it: no longer changed in place to
  add its field's path, and with `errors.ErrUnsupported` replaced by `encoding/json`'s error
  for it. `UnmarshalJSONFrom` reads the document's own decoder where it can, so its errors'
  paths and offsets are those in the document.
- [#162](https://github.com/neilotoole/jsoncolor/issues/162): An addressable value whose
  `MarshalJSONTo` declines with `errors.ErrUnsupported` is encoded with its pointer-receiver
  methods.
- [#109](https://github.com/neilotoole/jsoncolor/issues/109): `Encoder.Encode` returns the
  writer's error from the call that failed. A number split by the end of the `Decoder`'s read
  buffer is decoded whole. `Decoder.Decode` returns its reader's errors as they are: an
  `io.ErrUnexpectedEOF` is no longer turned into `io.EOF`, and digits read before a reader's
  error are no longer taken as a whole number.
- [#94](https://github.com/neilotoole/jsoncolor/issues/94): A `,string` field and an integer
  map key are colored as a whole, rather than with color codes inside the string.
- Struct fields are chosen as in `encoding/json`: of fields with the same name, which one is
  used; case-insensitive matching; fields promoted through embedding that leads back to the
  struct ([#97](https://github.com/neilotoole/jsoncolor/issues/97)); unexported embedded
  fields; and `omitempty` on an interface holding a typed nil. A struct type reached both by
  value and addressably uses the right pointer-receiver methods for its fields in each place.
- Decoding deeply nested input no longer takes time quadratic in its depth.
- Smaller decoding cases match `encoding/json`, such as `null` into a `**int` or a chan, func
  or complex value, `[0 1]` into a `[1]int`, a number with a leading zero, and a `time.Time`
  string with escapes.

## [v0.10.2](https://github.com/neilotoole/jsoncolor/releases/tag/v0.10.2)

A patch release with security and crash fixes, and
[`omitzero`](https://go.dev/doc/go1.24#encodingjsonpkgencodingjson). The v0.10
line is the last to support Go 1.25 and 1.26
([#134](https://github.com/neilotoole/jsoncolor/issues/134)); otherwise behavior
is unchanged from v0.10.1. v0.11.0 will require Go 1.27 and match its
`encoding/json` ([#90](https://github.com/neilotoole/jsoncolor/issues/90)).

### Fixed

- [#134](https://github.com/neilotoole/jsoncolor/issues/134): Security: deeply nested input no longer overflows the stack, which crashed the process. Decoding fails past 10,000 levels of nesting with a `*SyntaxError`, and deep input decodes in linear rather than quadratic time.
- [#134](https://github.com/neilotoole/jsoncolor/issues/134): Fixed a number of encoder and decoder crashes, involving self-referential types, values that contain themselves, deeply nested `MarshalJSON` output, some map key and array types, and slices of a byte type with value-receiver unmarshal methods ([#119](https://github.com/neilotoole/jsoncolor/issues/119)).
- [#125](https://github.com/neilotoole/jsoncolor/issues/125): Fixed a data race when a value's unmarshal method returns the same `*UnmarshalTypeError` more than once.
- [#109](https://github.com/neilotoole/jsoncolor/issues/109): A number split by the end of the `Decoder`'s read buffer is no longer decoded as two values.

### Added

- [#88](https://github.com/neilotoole/jsoncolor/issues/88): The `omitzero` struct tag option, as in `encoding/json` since Go 1.24. Fields already tagged `omitzero` are now omitted when zero.

## [v0.10.1](https://github.com/neilotoole/jsoncolor/releases/tag/v0.10.1)

[`MarshalIndent`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#MarshalIndent) now indents inline, and the documentation is brought up to date.
There are no exported API changes and no change to encoder output.

### Changed

- [#77](https://github.com/neilotoole/jsoncolor/issues/77): [`MarshalIndent`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#MarshalIndent) now indents inline, using the same [`Indenter`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Indenter) as [`Encoder.SetIndent`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Encoder.SetIndent), instead of marshaling compact and re-indenting the result with [`Indent`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Indent). Output is byte-identical to before, including `MarshalIndent(v, "", "")`, which keeps [`encoding/json`](https://pkg.go.dev/encoding/json)'s line-breaking behavior rather than the [`Encoder`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Encoder)'s disable-on-empty rule; `TestMarshalIndent_Parity` pins it against the previous algorithm across the encode corpus. Measured with `BenchmarkMarshalIndent` on an Apple M1 Max under Go 1.26.5 (`-count=10`, benchstat): 59% faster on the decoded `sakila_actor.json` document and 50% faster on a slice of 1,000 synthetic records, allocating about half the bytes.
- [#75](https://github.com/neilotoole/jsoncolor/issues/75): The fixed ANSI reset that closes every colorized token is now documented, on [`Color`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Color) and [`Colors`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Colors) and in a README "Color reset" section: why output is not safe to nest inside an already-styled region, and why an attribute-specific closer cannot be computed from an opaque prefix. Documentation only.

## [v0.10.0](https://github.com/neilotoole/jsoncolor/releases/tag/v0.10.0)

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

## [v0.9.1](https://github.com/neilotoole/jsoncolor/releases/tag/v0.9.1)

Documentation and repository housekeeping; no functional changes to the library.

- Add a package doc comment so [pkg.go.dev](https://pkg.go.dev/github.com/neilotoole/jsoncolor) shows a package overview.
- Add `CONTRIBUTING.md`, a Contributor Covenant `CODE_OF_CONDUCT.md`, and GitHub issue and pull request templates.
- Refresh `SECURITY.md`: update supported versions and switch to private vulnerability reporting.
- Restrict the CI workflows' `GITHUB_TOKEN` to least-privilege (`contents: read`) permissions.
- README: add Contributing and License sections, and point the release badge at the changelog.

## [v0.9.0](https://github.com/neilotoole/jsoncolor/releases/tag/v0.9.0)

- [#16](https://github.com/neilotoole/jsoncolor/issues/16): Add individually-configurable punctuation color fields — `Colors.Brackets`, `Colors.Braces`, `Colors.Comma`, and `Colors.Colon` — each falling back to `Colors.Punc` when unset, so existing configs are unaffected.
- [#19](https://github.com/neilotoole/jsoncolor/issues/19): Fix nondeterministic object key order when encoding `RawMessage`. Values are now re-encoded via on-the-fly tokenization, preserving source key order, instead of round-tripping through a `map`.
- [#37](https://github.com/neilotoole/jsoncolor/issues/37): Exported the `indenter` type (now `Indenter`) and added the `NewIndenter` constructor, so external callers can construct the indenter argument accepted by `Append`. The `Append` signature now reads `Append(b []byte, x interface{}, flags AppendFlags, clrs *Colors, indentr *Indenter)`.

## [v0.8.0](https://github.com/neilotoole/jsoncolor/releases/tag/v0.8.0)

- Bumped minimum Go version from 1.17 to 1.25.
- Updated dependencies to latest: `fatih/color` v1.19.0, `mattn/go-colorable` v0.1.14, `golang.org/x/sys` v0.45.0, and `golang.org/x/term` v0.43.0 (plus test-only `stretchr/testify` v1.11.1 and `segmentio/encoding` v0.5.4).
- Migrated the `golangci-lint` config to the v2 format; CI now runs `golangci-lint` v2.12.2 (action `v8`) and the test matrix targets Go 1.25 and 1.26.
- Modernized internal code to satisfy the updated linters (e.g. `reflect.Ptr`→`reflect.Pointer`, `io/ioutil`→`io`, `unsafe.Slice`/`unsafe.StringData` for string/byte conversion). No behavior change.

## [v0.7.2](https://github.com/neilotoole/jsoncolor/releases/tag/v0.7.2)

- [#38](https://github.com/neilotoole/jsoncolor/issues/38): Fix `TestCodec` failure on Go 1.22+ and update CI.
  - Use semantic JSON comparison in `TestCodec` to handle stdlib escape sequence changes.
  - Bump minimum Go version from 1.16 to 1.17.
  - Update CI workflows: expand test matrix to Go 1.17/1.24/1.26, fix `golangci-lint` workflow.

## [v0.7.1](https://github.com/neilotoole/jsoncolor/releases/tag/v0.7.1)

- [#27](https://github.com/neilotoole/jsoncolor/pull/27): Improved Windows terminal color support checking.

## [v0.7.0](https://github.com/neilotoole/jsoncolor/releases/tag/v0.7.0)

- [#21](https://github.com/neilotoole/jsoncolor/pull/21): Support for [`encoding.TextMarshaler`](https://pkg.go.dev/encoding#TextMarshaler).
- [#22](https://github.com/neilotoole/jsoncolor/pull/22): Removed redundant dependencies.
- [#26](https://github.com/neilotoole/jsoncolor/pull/26): Updated dependencies.
