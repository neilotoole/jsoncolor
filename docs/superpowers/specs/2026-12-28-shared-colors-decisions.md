# Shared `colors` package: decision log

Decisions made while implementing the
[design](2026-12-28-shared-colors-design.md). "Maintainer" marks those made by
the maintainer; the rest were made during unattended work and are open to
change in review.

| # | Decision | By | Why |
|---|---|---|---|
| 1 | One shared package, `jsoncolor/colors`, for the root package and `jsoncolor/v2` | Maintainer | They will be used side by side |
| 2 | Require `encoding/json/v2` from v0.12.0 | Maintainer | Removes a second mode to build, test and document |
| 3 | `jsoncolor.Colors`, `Color` and `DefaultColors` stay, as permanent aliases | Maintainer | Most callers need one import |
| 4 | `fatihcolor`'s output changes to matching endings | Maintainer | Its users get the #75 fix without changing code |
| 5 | Up to 5% slower is acceptable, with one round of optimization | Maintainer | Benchmarks can be revisited |
| 6 | One draft PR of separate commits, each reviewed by Claude and Codex for at most two rounds | Maintainer | |
| 7 | `Color`'s fields are unexported, and strings | | A `Color` can't be changed once made, so palettes can share one; the "no color" rule has one place to live |
| 8 | An empty prefix gives the zero `Color`, whatever the suffix | | Otherwise a color could write an ending with no beginning (as in #54), and fallbacks such as `Comma` to `Punc` would be ambiguous |
| 9 | `Raw` takes both ends, with no default suffix | | "None given" and "none wanted" can't be confused |
| 10 | `SGR` falls back to `Reset` for a code it can't undo | | Clearing too much is safer than leaking a style |
| 11 | `DefaultColors` keeps `\x1b[0m` | | Its output is unchanged, so golden files are too |
| 12 | The root package gets no wrappers for `SGR` and `Raw` | | One home for each function; adding them later is compatible |
| 13 | `colors.Colors` doesn't embed json/v2's `Options` yet | | Only `jsoncolor/v2` needs it, and adding it later is compatible for keyed literals |
| 14 | The fallback rules stay unexported, with the encoder | | `jsoncolor/v2` is to share the encoder, so there is one copy |
| 15 | The `goexperiment.jsonv2` build tags are removed too | | If Go retires the experiment, files that need its tag would silently leave the build |
| 16 | An error's offset leaves out the palette's own prefixes and suffixes, found by their text | | They can now be anything, not only `ESC [ ... m`. A color whose text is itself JSON, such as `Raw("[", "]")`, still gives a wrong offset, as it did before |
| 17 | Stop optimizing after one round | Maintainer | Colored punctuation is still slower than the 5% target; see below |
| 18 | The README advises `Raw` with `\x1b[0m` on Windows consoles without virtual terminal processing | | go-colorable, which translates codes there, handles only some of the codes that `SGR` ends with |

## Reviews

Each commit was reviewed by Claude and Codex, separately.

| Commit | Rounds | Outcome |
|---|---|---|
| Design | 2 | Gaps filled: `SGR()` with no codes, where fallbacks live, how v2 embeds `Options`, a wrong migration row |
| Require json/v2 | 2 | A dead error-wrapping path removed; stale comments fixed |
| Shared package | 2 | `appendPunc` had stopped being inlined; default output wasn't pinned by a test |
| Color endings | 2 | README example that didn't compile; error offsets counted `Raw` text; a test accepted wrong colors for quoted values |
| Faster endings | 1 | No findings to fix, so no second round |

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
| `DefaultColors` | +1.3% to +4.3% |
| `DefaultColors` with `Punc` set | +4.9% to +21.1% |

Before the last commit, colored output was at +5% to +30%. What remains for
colored punctuation is a function call for each character, which v0.11.1
inlined. One way to win it back is to build each punctuation character with
its color once per `Encode`, and append that.

## Follow-ups

- The `jsoncolor/v2` design's decision 13, separate palette types for v2, is
  superseded by this one.
- sq needs a change to one function, `JSONPalette`, and two tests, to build
  against this. With `colors.Raw(prefix, colors.Reset)` there, the tests of its
  `cli/output/jsonw` packages pass with the golden files as they are. It could
  then pass on its own suffixes, which it now throws away.
