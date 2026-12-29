# Shared `colors` package, and colors with their own ending

- **Status:** approved by the maintainer in conversation, 2026-12-28.
- **Target:** v0.12.0. This is a breaking release.
- **Issue:** [#75](https://github.com/neilotoole/jsoncolor/issues/75)
- **Decision log:** [2026-12-28-shared-colors-decisions.md](2026-12-28-shared-colors-decisions.md)

## Why

- The root package (the `encoding/json` API) and the coming `jsoncolor/v2`
  (the `encoding/json/v2` API) will be used side by side in one program. One
  palette value should work in both, without conversion.
- Every colored token ends with `\x1b[0m`, which clears all styling. JSON
  written inside styled text, such as a diff line with a background, loses
  that style at its first token, and a caller can't change it (#75).
- `Color` is unreleased in v2, and v0.x allows breaking the root package, so
  the change is cheapest now.

## Goals

1. A package `github.com/neilotoole/jsoncolor/colors` owns the palette types.
   The root package aliases them, and `jsoncolor/v2` will too.
2. A `Color` holds what is written before a token and what is written after.
3. The default palette's output stays byte for byte the same.
4. jsoncolor requires `encoding/json/v2`. `GOEXPERIMENT=nojsonv2` is no
   longer supported.

## Non-goals

- `jsoncolor/v2` itself. Its worktree is not touched.
- A general styling library to rival `fatih/color`. The package has what a
  JSON palette needs.
- Restoring the surrounding style. ANSI has no portable way to do that; a
  caller that knows the surrounding style can write an ending that sets it.

## API

```go
package colors // imports no JSON package so far (see below), nor fatih/color

const Reset = "\x1b[0m"

type Color struct{ /* unexported */ }     // zero value: no color
func Raw(prefix, suffix string) Color     // the caller controls both
func SGR(codes ...int) Color              // the ending is worked out
func (c Color) Prefix() string
func (c Color) Suffix() string
func (c Color) IsZero() bool

type Palette struct{ Null, Bool, Number /* ... */ Color }
func Default() *Palette

// Added later, in #185 (decision 24):
func IsColorTerminal(w io.Writer) bool
```

```go
package jsoncolor

type Color = colors.Color
type Palette = colors.Palette
func DefaultPalette() *Palette { return colors.Default() }

// Deprecated: the former names, Colors, DefaultColors and Encoder.SetColors.
```

- **`Raw`** writes the bytes given. An empty suffix means no ending. An empty
  prefix gives the zero `Color`, whatever the suffix, so that "no color"
  has one form, and the palette's fallbacks keep working.
- **`SGR`** ends the token by turning off only the attributes it set: 39 for
  a foreground, 49 for a background, 22 for bold and faint, and so on. A
  `38;5;n` or `38;2;r;g;b` group is one attribute. If any code is not one it
  knows how to undo, the ending is `Reset`, so nothing can leak. That
  includes 0, and a 38 or 48 without its whole group. With no codes, the
  result is the zero `Color`.
- **`fatihcolor.ToCoreColor`** builds its result with `SGR`, so its colors
  get matching endings. fatih/color doesn't export a color's codes, so they
  are parsed from the prefix it writes; if that fails, the ending is `Reset`.
- **The palette's fallbacks** (`Comma` and its like to `Punc`,
  `TextMarshaler` to `String`) are applied by the encoder, in the root
  package, which `jsoncolor/v2` is to share. They aren't exported.
- **The json/v2 option.** The v2 design (see below) makes the palette itself
  the `WithColors` option, which needs `Palette` to embed json/v2's
  `Options`. An alias can't add that, so `jsoncolor/v2` will add it to
  `colors.Palette`, which then imports `encoding/json/v2`: through an
  unexported alias, `type options = Options`, so that it isn't an exported
  field. Go 1.27's json/v2 panics on an option it doesn't know, so
  `jsoncolor/v2` still has to take the palette out before it calls json/v2.

The v2 design is a draft on the unmerged `jsoncolor-jsonv2` branches:
`docs/superpowers/specs/2026-12-08-jsonv2-api-design.md`.

## Migration

| Before | After |
|---|---|
| `jsoncolor.Colors` | `jsoncolor.Palette` |
| `jsoncolor.DefaultColors` | `jsoncolor.DefaultPalette` |
| `Encoder.SetColors` | `Encoder.SetPalette` |
| `jsoncolor.Color("\x1b[36m")` | `colors.SGR(36)`, or `colors.Raw("\x1b[36m", colors.Reset)` for the same bytes as before |
| `jsoncolor.Color{}` | unchanged |
| `len(c) == 0` | `c.IsZero()` |
| `string(c)`, `[]byte(c)` | `c.Prefix()`, `[]byte(c.Prefix())` |

The first three are optional: the old names still work, but are deprecated.

## Approaches considered

- **`v2` aliases the root's `Colors`.** No new package, but the palette API
  would live in the package for the older JSON API. Rejected.
- **Separate types in each package** (the v2 design's decision 13). A palette
  would have to be converted to be used in both. Rejected.
- **An additive `Resets *Colors`** beside the prefixes. Compatible, but two
  parallel palettes to keep in step. Rejected, as a breaking release is
  acceptable.
- **A shared package, with `Color` holding both ends.** Chosen.

## Checks

- The existing test suite passes, with expected output unchanged except
  where a test builds its own `Color`.
- Every kind of token is encoded with a distinct prefix and suffix per
  palette field, by each path through the encoder, and checked to be wrapped
  by its own pair.
- Benchmarks against v0.11.1: up to 5% slower is acceptable for colored
  output. At most one round of optimization; numbers go in the PR.
