# Shared `colors` package: decision log

Decisions made while implementing the
[design](2026-12-28-shared-colors-design.md). "Maintainer" marks those made by
the maintainer; the rest were made during unattended work and are open to
change in review.

| # | Decision | By | Why |
|---|---|---|---|
| 1 | One shared package, `jsoncolor/colors`, for the root package and `jsoncolor/v2` | Maintainer | They will be used side by side |
| 2 | Require `encoding/json/v2` from v0.12.0 | Maintainer | Removes a second mode to build, test and document |
| 3 | `jsoncolor.Colors`, `Color` and `DefaultColors` stay, as permanent aliases (two were later renamed, see 19 and 20) | Maintainer | Most callers need one import |
| 4 | `fatihcolor`'s output changes to matching endings | Maintainer | Its users get the #75 fix without changing code |
| 5 | Up to 5% slower is acceptable, with one round of optimization | Maintainer | Benchmarks can be revisited |
| 6 | One draft PR of separate commits, each reviewed by Claude and Codex for at most two rounds | Maintainer | |
| 7 | `Color`'s fields are unexported, and strings | | A `Color` can't be changed once made, so palettes can share one; the "no color" rule has one place to live |
| 8 | An empty prefix gives the zero `Color`, whatever the suffix | | Otherwise a color could write an ending with no beginning (as in #54), and fallbacks such as `Comma` to `Punc` would be ambiguous |
| 9 | `Raw` takes both ends, with no default suffix | | "None given" and "none wanted" can't be confused |
| 10 | `SGR` falls back to `Reset` for a code it can't undo | | Clearing too much is safer than leaking a style |
| 11 | The default palette keeps `\x1b[0m` | | Its output is unchanged, so golden files are too |
| 12 | The root package gets no wrappers for `SGR` and `Raw` | | One home for each function; adding them later is compatible |
| 13 | `colors.Palette` doesn't embed json/v2's `Options` yet | | Only `jsoncolor/v2` needs it, and adding it later is compatible for keyed literals |
| 14 | The fallback rules stay unexported, with the encoder | | `jsoncolor/v2` is to share the encoder, so there is one copy |
| 15 | The `goexperiment.jsonv2` build tags are removed too | | If Go retires the experiment, files that need its tag would silently leave the build |
| 16 | An error's offset leaves out the palette's own prefixes and suffixes, found by their text | | They can now be anything, not only `ESC [ ... m`. A color whose text is itself JSON, such as `Raw("[", "]")`, still gives a wrong offset, as it did before. So can one whose text is the start of another's and then JSON, such as `Raw("<", ">")` for numbers with `Raw("<1", "")` for strings, or one that ends with a newline, if the indenter's prefix isn't whitespace |
| 17 | Stop optimizing after one round | Maintainer | Colored punctuation is still slower than the 5% target; see below |
| 18 | The README advises `Raw` with `\x1b[0m` on Windows consoles without virtual terminal processing | | go-colorable, which translates codes there, handles only some of the codes that `SGR` ends with |
| 19 | The palette type is `Palette`, not `Colors`, in `colors` and in the root package | Maintainer | `colors.Colors` repeats itself, and `Palette` says what it is |
| 20 | `DefaultColors` is renamed `DefaultPalette`, and `Encoder.SetColors` is renamed `Encoder.SetPalette` | Maintainer | To match the type's name |
| 21 | The package is `colors`, not `color` | | `color` would clash with `fatih/color` and `image/color`, and with variables named `color` |
| 22 | The root package's former names, `Colors`, `DefaultColors` and `Encoder.SetColors`, stay as deprecated ones. `colors` and `jsoncolor/v2` don't get them | Maintainer | Code that uses only the default palette needs no change to upgrade |
| 23 | Of the former names, only `SetColors` has a `go:fix` directive | Maintainer | Go 1.27's `go fix` changes nothing in a package with one such use inside another, as in `SetColors(DefaultColors())` or `SetColors(&Colors{})`. Most users of color call `SetColors` |
| 24 | `IsColorTerminal` moves to `colors`, and `jsoncolor.IsColorTerminal` calls it. `jsoncolor/v2` gets no copy. `colors` now imports `golang.org/x/term` and, on Windows, `golang.org/x/sys` (made in [#185](https://github.com/neilotoole/jsoncolor/pull/185)) | Maintainer | Both packages need it, and v2's users already import `colors` for `SGR`, so they needn't import the root package. The module already requires both, so no module is added |
| 25 | `IsColorTerminal` treats `FORCE_COLOR=0` and `false` as off, in any case and ignoring spaces around them, as sq does. `supports-color` does so for exactly `0` and `false`. Other values that aren't empty force color; `2` and `3` don't select a color depth | Maintainer | Someone who sets `FORCE_COLOR=0` means color to be off, and escape codes in piped JSON break it, where missing color costs little. It departs from force-color.org, which says any value that isn't empty forces color |

## Reviews

Each commit was reviewed by Claude and Codex, separately.

| Commit | Rounds | Outcome |
|---|---|---|
| Design | 2 | Gaps filled: `SGR()` with no codes, where fallbacks live, how v2 embeds `Options`, a wrong migration row |
| Require json/v2 | 2 | A dead error-wrapping path removed; stale comments fixed |
| Shared package | 2 | `appendPunc` had stopped being inlined; default output wasn't pinned by a test |
| Color endings | 2 | README example that didn't compile; error offsets counted `Raw` text; a test accepted wrong colors for quoted values |
| Faster endings | 1 | No findings to fix, so no second round |
| Rename to `Palette`, and the whole PR | 2 | `go fix` changed nothing for `SetColors(&Colors{})`; color writes for unsorted maps and for some nil values weren't tested; doc gaps |

Not done: Codex asked for error offsets to be right even for colors whose
text is itself JSON (decision 16).

## Performance

Instructions executed per `Encode` against v0.11.1, on an Apple M-series
machine. The machine was too busy for timings to mean anything; instruction
counts hardly depend on load, but aren't time. `scripts/benchcmp.sh -b v0.11.1`
should be run on a quiet machine before the release.

| Output | Change |
|---|---|
| Plain | -0.1% to +2.2% |
| Default palette | +1.3% to +4.3% |
| Default palette with `Punc` set | +4.9% to +21.1% |

Before the last commit, colored output was at +5% to +30%. What remained for
colored punctuation was a function call for each character, which v0.11.1
inlined.

### After the merge

Each punctuation character is now made with its color once, kept from one call
to the next, and written with one append. It is made again only when the
palette's punctuation colors change. Against v0.11.1, with `Encoder.Encode`
unless noted, in CPU cycles and instructions, as the machine was still too busy
for timings:

| Palette | Output | Cycles before | Cycles after | Instructions before | Instructions after |
|---|---|---|---|---|---|
| `Punc` set | 20 records | +16% to +17% | 0% to +1% | +14% | -2% |
| `Punc` set | 200 numbers, mostly punctuation | +31% to +32% | +4% to +5% | +27% | -3% |
| `Punc` set | `[1]` | +17% to +22% | +19% | +16% | +17% |
| `Punc` set | `[1]`, with `Append` | +20% to +21% | +41% to +47% | +11% to +15% | +36% to +39% |
| Default | 20 records | +4% | +3% to +4% | +2% | +2% |
| Default | 200 numbers | +3% to +4% | +6% to +10% | +6% | +6% |
| Default | `[1]` | +1% | +6% to +7% | +4% | +4% |
| None | 20 records | +1% | -1% | +1% | +1% |
| None | `[1]` | +1% to +3% | +2% to +6% | +2% | +2% |

Ranges are over two runs, as cycles vary with the load too.
`BenchmarkEncodePunc` covers colored punctuation.

Each call compares the text of the palette's punctuation colors with a copy.
Comparing the addresses of the strings is faster, but wrong for a string whose
memory is used again, such as one decoded with `DontCopyString`. So with
colored punctuation:

- `Encode` gains nothing on a value as small as `[1]`.
- `Append` also borrows the characters from a pool. That makes it slower than
  before for a list of up to two numbers, about the same for three or four, and
  faster for more.
- Encoding small values with palettes of different colors in turn is slower
  than before, as the characters are made again on each call.

## Follow-ups

- The `jsoncolor/v2` design's decision 13, separate palette types for v2, is
  superseded by this one.
- sq needs a change to one function, `JSONPalette`, and two tests, to build
  against this. With `colors.Raw(prefix, colors.Reset)` there, the tests of its
  `cli/output/jsonw` packages pass with the golden files as they are. It could
  then pass on its own suffixes, which it now throws away.
