# Coloring encoding/json/v2 output: why the palette must travel with the call

- **Date:** 2026-12-12
- **Project:** [github.com/neilotoole/jsoncolor](https://github.com/neilotoole/jsoncolor)
- **Audience:** Go programmers designing a library that extends
  `encoding/json/v2`, and anyone asked to add terminal colors to it

This is a record of how we chose the API for coloring JSON produced the
`encoding/json/v2` way, and of the wrong turns we took first. Each wrong
turn looked reasonable at the time, and each one fails for the same
reason. We wrote this so the next person can skip them.

## Background

### jsoncolor today

jsoncolor is a drop-in replacement for `encoding/json` that can color its
output for a terminal. The API is `encoding/json`'s, plus a palette on
the `Encoder`:

```go
enc := jsoncolor.NewEncoder(os.Stdout)
enc.SetIndent("", "  ")
enc.SetColors(jsoncolor.DefaultColors())
err := enc.Encode(v)
```

A palette (`*jsoncolor.Colors`) holds one ANSI prefix per kind of output.
Most fields are chosen by **JSON token**: `Key`, `String`, `Number`,
`Bool`, `Null`, and the punctuation fields. Three are chosen by **Go
type**:

| Field | Applies to |
|---|---|
| `Time` | a `time.Time` |
| `Bytes` | a `[]byte`, written as base64 |
| `TextMarshaler` | a value written by its `MarshalText` or `AppendText` method |

Users rely on these. A timestamp column and a string column print in
different colors, even when the strings look alike.

### encoding/json/v2

Go 1.25 added `encoding/json/v2` and `encoding/json/jsontext` as an
experiment (`GOEXPERIMENT=jsonv2`). This work used Go 1.27, where the
experiment is on by default. The v2 API is shaped differently from v1:

- There is no `Encoder` type in the `json` package. Values are encoded by
  functions: `Marshal(v, opts...)`, `MarshalWrite(w, v, opts...)`, and
  `MarshalEncode(enc, v, opts...)`, which encodes onto a
  `*jsontext.Encoder`.
- All configuration is per call, through variadic `json.Options`, such as
  `jsontext.WithIndent("  ")` or `json.Deterministic(true)`. `Options` is
  an interface that only stdlib can implement. Stdlib panics if it is
  given an option type it does not know.
- Custom encoding is done with `MarshalJSONTo(*jsontext.Encoder)` methods
  or with per-type functions passed through `json.WithMarshalers`.

### The question

What should `github.com/neilotoole/jsoncolor/v2` look like? It had two
goals, in this order:

1. **Drop-in.** A program using `encoding/json/v2` switches by changing
   the import. Colored calls look like plain calls with colors added, and
   `jsoncolor/v2` mixes freely with stdlib: the same options, marshalers,
   and error types work in both.
2. **v1 color parity.** For the same palette and value, the colors match
   v1's, including the three type-based colors.

### The candidates

Every design came down to where the palette lives:

```go
// The writer: wrap the destination.
err := json.MarshalWrite(jsoncolor.NewColorWriter(w, palette), v, opts...)

// An option: pass the palette with the other options.
b, err := jsoncolor.Marshal(v, opts..., jsoncolor.WithColors(palette))

// A configured marshaler: a value that owns the palette and the call.
b, err := jsoncolor.NewColorMarshaler(palette).Marshal(v, opts...)

// A v1-style Encoder, added to the v2 package.
enc := jsoncolor.NewEncoder(w)
enc.SetColors(palette)
err := enc.Encode(v)
```

We also considered combining the writer with one of the others.

## The answer

**The palette is an option.** `jsoncolor/v2` re-exports `encoding/json/v2`
and adds `WithColors`:

```go
import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"

	jsoncolor "github.com/neilotoole/jsoncolor/v2"
)

opts := jsonv2.JoinOptions(jsontext.WithIndent("  "), jsonv2.Deterministic(true))
plain, err := jsonv2.Marshal(v, opts)                                       // stdlib
colored, err := jsoncolor.Marshal(v, opts, jsoncolor.WithColors(palette))   // same call, colored
```

The reason fits in one sentence: **color by Go type can be chosen only
while the value is being encoded, so jsoncolor must receive the Go value
and the palette in the same call.** Once JSON bytes exist, a `time.Time`
and a string holding the same timestamp are the same bytes:

```json
{"time":"2026-12-12T18:30:00Z","text":"2026-12-12T18:30:00Z"}
```

In json/v2, configuration that travels with a call is an option.
v1's `SetColors` configured the `Encoder`, which was v1's unit of
configuration. In v2 that unit is the option list.

## The wall

Four facts decide the question. We learned each of them late.

1. **Stdlib json/v2 cannot write color.** It writes only valid JSON. A
   `WithMarshalers` function that returns ANSI codes around a value is
   rejected, and codes inside a string are escaped:

   ```text
   // ANSI codes around the value:
   json: cannot marshal from Go time.Time: invalid character '\x1b' at start of value
   // ANSI codes inside the string:
   {"t":"\u001b[35m1970-01-01T00:00:00Z\u001b[0m"}
   ```

   No design can make `encoding/json/v2.Marshal` itself return colored
   output. "Compatible with json/v2" can only mean shared types and
   options and the same call shapes. It cannot mean that stdlib colors.

2. **Anything after encoding sees only bytes.** An `io.Writer`, a pass
   over a `[]byte`, and a `jsontext.Encoder`'s destination can all color
   by token. None of them can recover the type-based colors.

3. **Inside the call, types can be recovered.** jsoncolor can append its
   own function to the caller's `WithMarshalers`, matching `time.Time`,
   byte slices, and text marshalers. For each value, the function records
   its Go type and its offset in the output (`jsontext.Encoder.OutputOffset`),
   then returns `errors.ErrUnsupported`. Stdlib then encodes the value
   exactly as it would have. A pass over the finished JSON gives each
   recorded token its type color, but only after checking that a string
   token really starts at that offset, at the same JSON path, with the
   expected text. This works only when jsoncolor makes the call itself,
   or is handed something to pass into it.

4. **json/v2's per-call configuration is `Options`.** A palette that
   travels with the call is either an option, or a receiver that owns the
   call, like the configured marshaler or the Encoder. A receiver changes
   the call shape. An option does not.

## How we got there

### 1. We compared designs on prototypes that skipped the requirement

The first prototypes of the option design and of the writer both colored
by token. Stdlib encoded, then a scanner colored the bytes, so times and
byte slices got the `String` color in both. Type-based colors were
already required, but both prototypes left them for later.

With the same gap in both, the comparison turned on things where the
writer looked better. It streams. It colors output from stdlib and from a
`jsontext.Encoder`. It never makes stdlib panic. Buffered, it was 5 to 13%
faster than the option prototype. The writer became the public preview.

**Mistake:** we compared designs on what made them different, and left
out the one requirement that decides between them. The benchmarks
measured designs that did not yet do the job.

### 2. We treated color as a property of the destination

The writer is a natural model: color is about the terminal, the terminal
is the destination, so wrap the destination. That model is right for
token colors and wrong for type colors. A check from a separate Go
module showed this. With distinct `Time` and `String` colors, v1 colored
a `time.Time` and an identical string differently. The writer preview,
and stdlib through the writer, colored both as strings. `Bytes` and
`TextMarshaler` colors were lost the same way.

**Mistake:** we asked "where do the bytes go?" before "where does the Go
type exist?"

### 3. We patched the writer to see types

Next, `jsoncolor/v2.MarshalWrite` learned to recognize a `*ColorWriter`
passed to it directly. It then encoded with the recording function from
fact 3 and colored times correctly. A runnable example showed magenta
times next to green strings.

It worked for that exact call only. Wrap the writer in a `bufio.Writer`
or `io.MultiWriter` and the type check fails without a sound: the output
is still colored, but times are back to the string color. Stdlib's
`MarshalWrite`, given the same writer, never produced type colors at
all.

**Mistake:** we passed call-time information through a type check on the
destination. The colors then depended on how the caller had assembled its
writers, which the caller cannot see.

### 4. We fixed type colors by giving up the goal

Once we saw that the palette has to come with the call, we recommended
the configured marshaler, with the writer kept for token streams:

```go
m := jsoncolor.NewColorMarshaler(palette)
err := m.MarshalWrite(w, v, opts...)
```

On colors it was right. Its output matched v1's encoder byte for byte,
compact and indented, through any wrapped writer. But every colored call
changed from `json.MarshalWrite(...)` to `m.MarshalWrite(...)`, which is
not drop-in, the first goal. We had weighed the option design's one
failure, a panic when an option list containing `WithColors` reaches
stdlib, more heavily than that goal.

We first described this design as "an explicit type-aware encoder." That
sounded like the v1-style Encoder, and had to be explained again.

**Mistake:** we put secondary safety properties above the main goal, and
did not write the ranking down, so nobody examined the trade.

### 5. Our examples avoided the hard case

Every example imported only `jsoncolor/v2`. Each snippet looked fine, and
none tested compatibility with stdlib. Then the maintainer asked for an
example importing both packages that colors the output of
`jsonv2.Marshal`. The only honest version took two steps: encode with
stdlib, then pass the bytes through the color writer. The time came out
in the string color. Running that example exposed the problem in a way
the design text had not.

**Mistake:** we never wrote the example a skeptical user writes first,
with stdlib and jsoncolor side by side.

## What the option design still costs

The option design keeps every json/v2 signature. Calls without a palette
forward to stdlib, and calls with one go through jsoncolor, which sees
the Go values and applies v1's type colors. The types are stdlib's own,
so options, marshalers, and errors move freely between the two packages.
The recording function, its checks, and the v1 parity test carry over
from the configured-marshaler prototype unchanged.

The cost is **shared option lists**. Stdlib panics on option types it
doesn't know, so an option list containing `WithColors` panics if it is
passed to stdlib. There are two ways to handle that:

- **Document it.** The panic is loud, not silent, and happens only when
  one list goes to both packages. Keep `WithColors` out of shared lists.
  We start here.
- **Hide the palette in an option stdlib accepts.** For example, a
  jsoncolor marker could go in the `WithUnmarshalers` slot, which
  `Marshal` ignores. Stdlib would then write plain JSON, which is correct.
  But a later `WithColors` would silently replace any unmarshalers set
  earlier in the same list. That is worse than a panic, so we would do it
  only if shared lists prove common.

The color writer stays for the one case an option cannot cover: output
that a caller's own `jsontext.Encoder` writes token by token. It colors
by token, and its documentation says so.

## For the next person

1. **Write the parity test first.** Encode a `time.Time` next to a string
   holding the same text, with distinct `Time` and `String` colors, and
   compare with v1. Any design that fails is out, whatever its benchmarks
   say.
2. **Find where the Go type exists before deciding where color is
   applied.** Color by type can be applied only where the type is known,
   which is inside encoding.
3. **Write the side-by-side example early.** Import stdlib as `jsonv2` and
   your package as `jsoncolor`, and pass the same options to both. If the
   colored call doesn't look like the plain one, the design is not
   drop-in.
4. **Rank the requirements in writing.** Here: color parity and drop-in
   call shape first, then how each design fails, then speed.
5. **Benchmark only designs that meet the requirements.** Our early
   numbers favored the writer because neither prototype did the hard
   part.

## References

Commits in [neilotoole/jsoncolor](https://github.com/neilotoole/jsoncolor):

| Commit | Branch | What it was |
|---|---|---|
| `5d3f799` | `neilotoole/jsoncolor-jsonv2` | Option prototype, token colors only |
| `8e4a572` | `neilotoole/jsoncolor-jsonv2-option-a` | Writer prototype, token colors only |
| `a9defcf` | `neilotoole/jsoncolor-jsonv2-public-api` | Public writer preview and benchmarks |
| `92eeaef` | `neilotoole/jsoncolor-jsonv2-time-color` | Time colors through a writer passed directly |
| `2404ad4` | `neilotoole/jsoncolor-jsonv2-option-c` | Configured marshaler plus writer, matching v1 |
| `d585d73` | `neilotoole/jsoncolor-jsonv2-option-c` | Tests and example using stdlib alongside jsoncolor |

The [design document](2026-12-08-jsonv2-api-design.md) labels the
candidates: A for the writer, B1 for the configured marshaler, B2 for the
v1-style Encoder, C for a combination, and D for the option.
