# Changelog

Breaking changes are annotated with ☢️.

History: this package started as an extract of [`sq`](https://github.com/neilotoole/sq)'s JSON
encoding package, which itself was a fork of the
[`segmentio/encoding`](https://github.com/segmentio/encoding) JSON encoding package. Note that the
original `sq` JSON encoder was forked from Segment's codebase at `v0.1.14`, so
the codebases have diverged significantly by now.

## [Unreleased](https://github.com/neilotoole/jsoncolor/compare/v0.11.1...HEAD)

### Added

- The [`jsoncolor/v2`](https://pkg.go.dev/github.com/neilotoole/jsoncolor/v2) package has the [`encoding/json/v2`](https://pkg.go.dev/encoding/json/v2) API. Its `Marshal` and `MarshalWrite` color their output when given a palette with the `WithPalette` option. It is a development preview: colored output is buffered, and its API may change. The new example CLI [`jc2`](https://github.com/neilotoole/jsoncolor/tree/master/cmd/jc2) uses it. See the [guide](https://github.com/neilotoole/jsoncolor/blob/master/docs/jsonv2-user-guide.md) ([#185](https://github.com/neilotoole/jsoncolor/pull/185)).
- The [`colors`](https://pkg.go.dev/github.com/neilotoole/jsoncolor/colors) package has the palette types, `Palette` and `Color`, and `Default`, which returns the default palette. `jsoncolor` and `jsoncolor/v2` share them, so one palette works in both. `jsoncolor.Palette` and `jsoncolor.Color` are aliases of its types. Its [`IsColorTerminal`](https://pkg.go.dev/github.com/neilotoole/jsoncolor/colors#IsColorTerminal) reports whether a writer is a color terminal; `jsoncolor.IsColorTerminal` now calls it.
- A color can have its own ending, so that colored JSON can be written inside styled text without clearing that style. [`colors.SGR`](https://pkg.go.dev/github.com/neilotoole/jsoncolor/colors#SGR) makes a color that turns off only what it turns on, and [`colors.Raw`](https://pkg.go.dev/github.com/neilotoole/jsoncolor/colors#Raw) one with the prefix and suffix it is given ([#75](https://github.com/neilotoole/jsoncolor/issues/75)).

### Changed

- `jsoncolor.Colors` is renamed `jsoncolor.Palette`, `DefaultColors` is renamed `DefaultPalette`, and `Encoder.SetColors` is renamed `Encoder.SetPalette`. The old names still work, but are deprecated. Once your code builds with this version, `go fix ./...` replaces direct calls to `SetColors`; replace the other names by hand.
- ☢️ `Color` is a struct with a prefix and a suffix (was a `[]byte` prefix). Replace `jsoncolor.Color("\x1b[36m")` with `colors.SGR(36)`, or, for the same output as before, with `colors.Raw("\x1b[36m", colors.Reset)`. Replace `string(c)` with `c.Prefix()`, and `len(c) == 0` with `c.IsZero()`. The output of the default palette is unchanged.
- ☢️ `Palette` has an unexported field, so that `jsoncolor/v2` can take a palette as an [`encoding/json/v2`](https://pkg.go.dev/encoding/json/v2) option. A `Palette` literal must name its fields, as in `jsoncolor.Palette{Number: colors.SGR(36)}`, and code that sets its fields by reflection must skip unexported ones ([#185](https://github.com/neilotoole/jsoncolor/pull/185)).
- ☢️ Colors that [`fatihcolor`](https://pkg.go.dev/github.com/neilotoole/jsoncolor/helper/fatihcolor) converts end by turning off only what they turn on, such as with `\x1b[39m` for a foreground color. A style that `SGR` can't turn off still ends with `\x1b[0m`, as all did previously ([#75](https://github.com/neilotoole/jsoncolor/issues/75)).
- ☢️ `IsColorTerminal` treats `FORCE_COLOR=0` and `FORCE_COLOR=false` as turning color off, as the npm package [`supports-color`](https://github.com/chalk/supports-color) and [`sq`](https://github.com/neilotoole/sq) do. Previously, like any value that isn't empty, they turned color on, as [force-color.org](https://force-color.org/) says.
- ☢️ The [`encoding/json/v2`](https://pkg.go.dev/encoding/json/v2) package is required, so `jsoncolor` no longer builds with `GOEXPERIMENT=nojsonv2`. If you build with that setting, stay on v0.11.x.

### Fixed

- In the JSON of a `RawMessage`, or from a marshaling method such as `MarshalJSON`, a string, number, bool or null that follows an empty object in an array, as in `[{},"a",1]`, gets its own color. Previously it got the color of a key. `Tokenizer.IsKey` is likewise no longer true for such a value.
- With `SetTrustRawMessage(true)`, malformed JSON with a comma outside an array or object, such as `{},1`, no longer panics, and a closing bracket out of place, as in `{}}`, is no longer dropped. Such JSON is written as it is. For both, `Tokenizer` now sets `Err`.
- The example CLI [`jc`](https://github.com/neilotoole/jsoncolor/tree/master/cmd/jc) writes `-o` output for an existing file to a new file beside it, then renames that over it. Previously a failed write, as on a full disk, left the file cut short, even if it was also the input. The new file has the old one's mode and, on Unix, its owner and group, but not its extended attributes or ACLs, and a program that has the old file open goes on using that. `jc` still writes in place, where a failed write can cut the file short, if a new file can't take its place, as when the directory can't be written or, on Unix, the file has another hard link, and if its own output or errors go to the file ([#185](https://github.com/neilotoole/jsoncolor/pull/185)).
- `jc` never writes colors to the `-o` file. Previously it did if `FORCE_COLOR` was set. It also reports an error for arguments that aren't flags, which it ignored: to turn color off, use `jc -c=false`, not `jc -c false` ([#185](https://github.com/neilotoole/jsoncolor/pull/185)).

## [v0.11.1](https://github.com/neilotoole/jsoncolor/releases/tag/v0.11.1)

### Fixed

- A `*jsontext.SyntacticError` that a `MarshalJSON`, `MarshalText` or `AppendText` method returns is converted to a `*SyntaxError` in the `*MarshalerError`, and a `jsontext` I/O error to the error the reader returned, as `encoding/json` does. Previously they were returned as they were.
- A nested `MarshalJSONTo` method that returns a typed-nil `*SyntaxError` no longer panics.
- Fields tagged `,string` now pass the option to `MarshalJSONTo`, and errors from `UnmarshalJSONFrom` on those fields carry the field path and byte offset as in `encoding/json` ([#181](https://github.com/neilotoole/jsoncolor/issues/181)).

## [v0.11.0](https://github.com/neilotoole/jsoncolor/releases/tag/v0.11.0)

`jsoncolor` now tracks Go 1.27's [`encoding/json`](https://pkg.go.dev/encoding/json), and requires Go 1.27. Output, decoding and errors closely follow its default behavior, apart from the differences under [Relationship to `encoding/json`](https://github.com/neilotoole/jsoncolor#relationship-to-encodingjson). Encoding is about as fast as in v0.10.1 ([#126](https://github.com/neilotoole/jsoncolor/issues/126)). This release includes the fixes in v0.10.2. It does not yet implement an API compatible with [`encoding/json/v2`](https://pkg.go.dev/encoding/json/v2); that will come in a later release.

### Added

- [`Decoder.Token`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Decoder.Token) and [`Decoder.More`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Decoder.More) ([#135](https://github.com/neilotoole/jsoncolor/issues/135)).
- ☢️ The `omitzero` ([#88](https://github.com/neilotoole/jsoncolor/issues/88)) and [`embed`](https://pkg.go.dev/encoding/json/v2) ([#103](https://github.com/neilotoole/jsoncolor/issues/103)) struct tag options.
- ☢️ Support for values with an `AppendText` ([`encoding.TextAppender`](https://pkg.go.dev/encoding#TextAppender)), [`MarshalJSONTo`](https://pkg.go.dev/encoding/json/v2#MarshalerTo) or [`UnmarshalJSONFrom`](https://pkg.go.dev/encoding/json/v2#UnmarshalerFrom) method ([#90](https://github.com/neilotoole/jsoncolor/issues/90)).
- Map keys of more types, including floats, interfaces and pointers ([#90](https://github.com/neilotoole/jsoncolor/issues/90), [#107](https://github.com/neilotoole/jsoncolor/issues/107)).

### Changed

- ☢️ The minimum Go version is 1.27 (was 1.25).
- ☢️ Some output, and many error types, messages and offsets, now match `encoding/json`. If your code compares output byte for byte, or checks errors, test it against this release ([#90](https://github.com/neilotoole/jsoncolor/issues/90), [#107](https://github.com/neilotoole/jsoncolor/issues/107), [#116](https://github.com/neilotoole/jsoncolor/issues/116), [#128](https://github.com/neilotoole/jsoncolor/issues/128)).
- ☢️ Decoding goes on past an error such as a type mismatch, and returns the first, as `encoding/json` does. Previously it stopped at the first error ([#129](https://github.com/neilotoole/jsoncolor/issues/129)).
- ☢️ A `Decoder` treats its reader's `io.EOF` as `encoding/json` does: after a complete value, it ends the stream. Previously it could read on ([#135](https://github.com/neilotoole/jsoncolor/issues/135)).
- ☢️ Struct tags are parsed as Go 1.27's `encoding/json` parses them, and a struct with a field with the [`format`](https://pkg.go.dev/encoding/json/v2) option fails to encode or decode, as in `encoding/json` ([#104](https://github.com/neilotoole/jsoncolor/issues/104)).
- ☢️ A `time.Duration` decodes only from a number of nanoseconds, not from a string such as `"1s"` ([#108](https://github.com/neilotoole/jsoncolor/issues/108)).
- Encoding values with marshaling methods, and some maps, allocates much less ([#99](https://github.com/neilotoole/jsoncolor/issues/99), [#100](https://github.com/neilotoole/jsoncolor/issues/100), [#162](https://github.com/neilotoole/jsoncolor/issues/162)).
- The changelog moved from `README.md` to `CHANGELOG.md`.

### Fixed

- ☢️ Crashes, stack overflows and slow decoding on deeply nested input, which now fails past 10,000 levels, as in `encoding/json` ([#134](https://github.com/neilotoole/jsoncolor/issues/134)).
- Crashes on values that contain themselves, and on some map key, array and slice types ([#119](https://github.com/neilotoole/jsoncolor/issues/119), [#134](https://github.com/neilotoole/jsoncolor/issues/134), [#172](https://github.com/neilotoole/jsoncolor/pull/172)).
- `Decoder.Decode` returns as soon as a value is complete, rather than waiting for more input ([#114](https://github.com/neilotoole/jsoncolor/issues/114)).
- Appending to bytes taken from the input, such as those passed to `UnmarshalJSON`, no longer overwrites the rest of it ([#152](https://github.com/neilotoole/jsoncolor/issues/152), [#156](https://github.com/neilotoole/jsoncolor/issues/156), [#157](https://github.com/neilotoole/jsoncolor/issues/157)).
- ☢️ Errors from unmarshal methods are no longer changed in place ([#125](https://github.com/neilotoole/jsoncolor/issues/125), [#139](https://github.com/neilotoole/jsoncolor/issues/139), [#154](https://github.com/neilotoole/jsoncolor/issues/154), [#158](https://github.com/neilotoole/jsoncolor/issues/158)).
- Smaller fixes: `Encoder` write errors, numbers split across reads, coloring of `,string` fields, and struct field selection ([#94](https://github.com/neilotoole/jsoncolor/issues/94), [#97](https://github.com/neilotoole/jsoncolor/issues/97), [#109](https://github.com/neilotoole/jsoncolor/issues/109)).

## [v0.10.2](https://github.com/neilotoole/jsoncolor/releases/tag/v0.10.2)

A patch release with security and crash fixes, and
[`omitzero`](https://go.dev/doc/go1.24#encodingjsonpkgencodingjson). The v0.10
line is the last to support Go 1.25 and 1.26
([#134](https://github.com/neilotoole/jsoncolor/issues/134)); otherwise behavior
is unchanged from v0.10.1. v0.11.0 will require Go 1.27 and match its
`encoding/json` ([#90](https://github.com/neilotoole/jsoncolor/issues/90)).

### Fixed

- ☢️ [#134](https://github.com/neilotoole/jsoncolor/issues/134): Security: deeply nested input no longer overflows the stack, which crashed the process. Decoding fails past 10,000 levels of nesting with a `*SyntaxError`, and deep input decodes in linear rather than quadratic time.
- [#134](https://github.com/neilotoole/jsoncolor/issues/134): Fixed a number of encoder and decoder crashes, involving self-referential types, values that contain themselves, deeply nested `MarshalJSON` output, some map key and array types, and slices of a byte type with value-receiver unmarshal methods ([#119](https://github.com/neilotoole/jsoncolor/issues/119)).
- [#125](https://github.com/neilotoole/jsoncolor/issues/125): Fixed a data race when a value's unmarshal method returns the same `*UnmarshalTypeError` more than once.
- [#109](https://github.com/neilotoole/jsoncolor/issues/109): A number split by the end of the `Decoder`'s read buffer is no longer decoded as two values.

### Added

- ☢️ [#88](https://github.com/neilotoole/jsoncolor/issues/88): The `omitzero` struct tag option, as in `encoding/json` since Go 1.24. Fields already tagged `omitzero` are now omitted when zero.

## [v0.10.1](https://github.com/neilotoole/jsoncolor/releases/tag/v0.10.1)

[`MarshalIndent`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#MarshalIndent) now indents inline, and the documentation is brought up to date.
There are no exported API changes and no change to encoder output.

### Changed

- [#77](https://github.com/neilotoole/jsoncolor/issues/77): [`MarshalIndent`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#MarshalIndent) now indents inline, using the same [`Indenter`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Indenter) as [`Encoder.SetIndent`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Encoder.SetIndent), instead of marshaling compact and re-indenting the result with [`Indent`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Indent). Output is byte-identical to before, including `MarshalIndent(v, "", "")`, which keeps [`encoding/json`](https://pkg.go.dev/encoding/json)'s line-breaking behavior rather than the [`Encoder`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Encoder)'s disable-on-empty rule; `TestMarshalIndent_Parity` pins it against the previous algorithm across the encode corpus. Measured with `BenchmarkMarshalIndent` on an Apple M1 Max under Go 1.26.5 (`-count=10`, benchstat): 59% faster on the decoded `sakila_actor.json` document and 50% faster on a slice of 1,000 synthetic records, allocating about half the bytes.
- [#75](https://github.com/neilotoole/jsoncolor/issues/75): The fixed ANSI reset that closes every colorized token is now documented, on [`Color`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Color) and [`Colors`](https://pkg.go.dev/github.com/neilotoole/jsoncolor@v0.11.1#Colors) and in a README "Color reset" section: why output is not safe to nest inside an already-styled region, and why an attribute-specific closer cannot be computed from an opaque prefix. Documentation only.

## [v0.10.0](https://github.com/neilotoole/jsoncolor/releases/tag/v0.10.0)

Encoder correctness fixes, a fast path for uncolored output, a performance
pass against the segmentio upstream, and a stricter CI test run. There are no
exported API changes. The minor version bump signals that several of the
fixes change output at the byte level, so stored fixtures may need
regenerating; in particular, colored output from a partially populated
palette changes (see [#54](https://github.com/neilotoole/jsoncolor/issues/54)),
though nothing visible changes on a terminal.

- ☢️ [#73](https://github.com/neilotoole/jsoncolor/pull/73): Backspace and form feed in strings are now written as `\b` and `\f` instead of `\u0008` and `\u000c`. This matches [`encoding/json`](https://pkg.go.dev/encoding/json) since [Go 1.22](https://go.dev/doc/go1.22#encoding/json), which made the same change; this package had kept the older spelling. Both forms decode to the same bytes, so nothing changes semantically, but output containing either character differs byte-for-byte from earlier releases. Anything that compares encoder output against stored fixtures, golden files or checksums may need those regenerated.
- [#44](https://github.com/neilotoole/jsoncolor/issues/44): Fast-path the encode walk when no colors and no indenter are set, skipping the per-token nil-receiver dispatch. Output is byte-identical to the general walk, enforced by a parity test that also covers error paths.
- ☢️ [#53](https://github.com/neilotoole/jsoncolor/issues/53): [`Colors.TextMarshaler`](https://pkg.go.dev/github.com/neilotoole/jsoncolor@v0.11.1#Colors.TextMarshaler) falls back to [`Colors.String`](https://pkg.go.dev/github.com/neilotoole/jsoncolor@v0.11.1#Colors.String) when unset, the same way the granular punctuation fields fall back to [`Colors.Punc`](https://pkg.go.dev/github.com/neilotoole/jsoncolor@v0.11.1#Colors.Punc). Previously an unset field produced an uncolored token followed by a stray ANSI reset.
- ☢️ [#54](https://github.com/neilotoole/jsoncolor/issues/54): An empty [`Color`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Color) now emits neither a prefix nor a reset, as the [`Color`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Color) docs always promised. `&Colors{}` produces output identical to a nil palette, and [`DefaultColors()`](https://pkg.go.dev/github.com/neilotoole/jsoncolor@v0.11.1#DefaultColors) no longer emits a reset after every punctuation mark.
- ☢️ [#56](https://github.com/neilotoole/jsoncolor/issues/56): A nil embedded struct pointer no longer leaves a double or trailing comma behind, and an indented struct whose every field is omitted encodes as `{}`, matching [`encoding/json`](https://pkg.go.dev/encoding/json).
- [#58](https://github.com/neilotoole/jsoncolor/issues/58): A failed [`Encode`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Encoder.Encode) no longer leaks indenter depth into later [`Encode`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Encoder.Encode) calls on the same [`Encoder`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Encoder).
- ☢️ [#59](https://github.com/neilotoole/jsoncolor/issues/59): `omitempty` on a field promoted through an embedded struct pointer is evaluated on the promoted field, not on the pointer word. Previously zero-valued fields were emitted, and with the embedded pointer as the last field the check could read past the end of the struct.
- [#62](https://github.com/neilotoole/jsoncolor/issues/62): `map[string]RawMessage` with an invalid value now returns an error when map keys are unsorted instead of silently emitting invalid JSON. All map branches now roll the output buffer back to its entry length on error.
- CI runs the test suite under the race detector as well, which enables `checkptr` and would have caught the out-of-bounds read fixed in #59.
- [#65](https://github.com/neilotoole/jsoncolor/pull/65): Updated dependencies: `mattn/go-colorable` v0.1.15, `golang.org/x/sys` v0.47.0, and `golang.org/x/term` v0.45.0 (plus test-only `stretchr/testify` v1.12.1).
- [#66](https://github.com/neilotoole/jsoncolor/issues/66): A trusted [`RawMessage`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#RawMessage) that is not well-formed JSON no longer leaks indenter depth into later [`Encode`](https://pkg.go.dev/github.com/neilotoole/jsoncolor#Encoder.Encode) calls. End of input inside a container is now reported as a syntax error internally, so the verbatim fallback starts from a clean depth.
- ☢️ [#67](https://github.com/neilotoole/jsoncolor/issues/67): A nil `[]byte` is now a single null token colored by [`Colors.Null`](https://pkg.go.dev/github.com/neilotoole/jsoncolor@v0.11.1#Colors.Null), instead of a null nested inside the [`Colors.Bytes`](https://pkg.go.dev/github.com/neilotoole/jsoncolor@v0.11.1#Colors.Bytes) prefix with two resets.
- [#70](https://github.com/neilotoole/jsoncolor/issues/70): Fields promoted through an embedded struct pointer are skipped before anything is written when the pointer is nil, replacing the write-then-truncate rollback. No behavior change.
- [#73](https://github.com/neilotoole/jsoncolor/pull/73): Encoder performance. Strings are scanned for escapes eight bytes at a time and copied whole when clean; integers use a dedicated base-10 formatter; `map[string]string`, `map[string]bool` and `map[string][]string` no longer go through reflect and encode with zero allocations; struct member prefixes are precomputed; and the colorized walk decides indentation once per container. A per-shape head-to-head benchmark against the segmentio upstream, `BenchmarkCmp`, is included.

Taken together, the changes in this release alter encode time against v0.9.1 as follows, measured with `BenchmarkCmp` on an Apple M1 Max (Go 1.26, interleaved runs, benchstat). The colorless and colored columns use a nil palette and [`DefaultColors()`](https://pkg.go.dev/github.com/neilotoole/jsoncolor@v0.11.1#DefaultColors) respectively. The segmentio upstream reference cells did not move.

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
- ☢️ [#19](https://github.com/neilotoole/jsoncolor/issues/19): Fix nondeterministic object key order when encoding `RawMessage`. Values are now re-encoded via on-the-fly tokenization, preserving source key order, instead of round-tripping through a `map`.
- [#37](https://github.com/neilotoole/jsoncolor/issues/37): Exported the `indenter` type (now `Indenter`) and added the `NewIndenter` constructor, so external callers can construct the indenter argument accepted by `Append`. The `Append` signature now reads `Append(b []byte, x interface{}, flags AppendFlags, clrs *Colors, indentr *Indenter)`.

## [v0.8.0](https://github.com/neilotoole/jsoncolor/releases/tag/v0.8.0)

- ☢️ Bumped minimum Go version from 1.17 to 1.25.
- Updated dependencies to latest: `fatih/color` v1.19.0, `mattn/go-colorable` v0.1.14, `golang.org/x/sys` v0.45.0, and `golang.org/x/term` v0.43.0 (plus test-only `stretchr/testify` v1.11.1 and `segmentio/encoding` v0.5.4).
- Migrated the `golangci-lint` config to the v2 format; CI now runs `golangci-lint` v2.12.2 (action `v8`) and the test matrix targets Go 1.25 and 1.26.
- Modernized internal code to satisfy the updated linters (e.g. `reflect.Ptr`→`reflect.Pointer`, `io/ioutil`→`io`, `unsafe.Slice`/`unsafe.StringData` for string/byte conversion). No behavior change.

## [v0.7.2](https://github.com/neilotoole/jsoncolor/releases/tag/v0.7.2)

- [#38](https://github.com/neilotoole/jsoncolor/issues/38): Fix `TestCodec` failure on Go 1.22+ and update CI.
  - Use semantic JSON comparison in `TestCodec` to handle stdlib escape sequence changes.
  - ☢️ Bump minimum Go version from 1.16 to 1.17.
  - Update CI workflows: expand test matrix to Go 1.17/1.24/1.26, fix `golangci-lint` workflow.

## [v0.7.1](https://github.com/neilotoole/jsoncolor/releases/tag/v0.7.1)

- [#27](https://github.com/neilotoole/jsoncolor/pull/27): Improved Windows terminal color support checking.

## [v0.7.0](https://github.com/neilotoole/jsoncolor/releases/tag/v0.7.0)

- ☢️ [#21](https://github.com/neilotoole/jsoncolor/pull/21): Support for [`encoding.TextMarshaler`](https://pkg.go.dev/encoding#TextMarshaler).
- [#22](https://github.com/neilotoole/jsoncolor/pull/22): Removed redundant dependencies.
- ☢️ [#26](https://github.com/neilotoole/jsoncolor/pull/26): Updated dependencies, which need Go 1.17 or later.
