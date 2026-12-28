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

## Follow-ups

- The `jsoncolor/v2` design's decision 13, separate palette types for v2, is
  superseded by this one.
