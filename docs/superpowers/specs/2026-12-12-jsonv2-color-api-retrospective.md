# How jsoncolor/v2 arrived at colors as an option (D)

- **Date:** 2026-12-12
- **Companion to:** [the json/v2 API design](2026-12-08-jsonv2-api-design.md), section 6.3
- **Audience:** anyone asked "how should jsoncolor offer colors for
  `encoding/json/v2`?" before they spend a week finding the answer below

## The answer first

jsoncolor colors a value by two things: its JSON token (string, number,
key, and so on) and its **Go type** (`time.Time` gets `Time`, `[]byte`
gets `Bytes`, a `MarshalText` value gets `TextMarshaler`). The Go type
exists only while the value is being encoded. Once JSON bytes exist, a
`time.Time` and a string holding the same timestamp are identical:

```json
{"time":"2026-12-12T18:30:00Z","text":"2026-12-12T18:30:00Z"}
```

So **jsoncolor has to meet the value as a Go value, during encoding, not
afterwards as bytes.** The palette therefore has to arrive with the
encoding call. json/v2 has exactly one way to configure a call: its
`Options`. A palette carried in the options is Option D:

```go
colored, err := json.Marshal(v, opts, json.WithColors(palette))
```

D also meets the project's main goal. `jsoncolor` v1 is a drop-in
replacement for `encoding/json`: same functions, plus `SetColors` on the
`Encoder` you already use. json/v2 has no `Encoder` in its `json`
package, so the setting moves to where v2 keeps settings. Callers swap
the import and add one option. Every other API shape we tried either
loses the Go type or changes the call.

## The wall, stated precisely

These facts settle the question. We met each one late.

1. **Stdlib json/v2 cannot emit color.** It writes only valid JSON. A
   marshal function that returns ANSI codes around a value fails, and
   codes inside a string are escaped:

   ```go
   // Around the value:
   // json: cannot marshal from Go time.Time: invalid character '\x1b' at start of value
   // Inside the string:
   // {"t":"\u001b[35m1970-01-01T00:00:00Z\u001b[0m"}
   ```

   So no call to `encoding/json/v2.Marshal` can produce colored output, by
   any design. "Compatible with json/v2" has to mean shared types and
   options, and the same call shapes, not stdlib producing color.

2. **Anything downstream of encoding sees only bytes.** An `io.Writer`, a
   post-pass over `[]byte`, or a `jsontext.Encoder` destination colors by
   token. It cannot recover `Time`, `Bytes`, or `TextMarshaler` colors.

3. **Types can be recovered only from inside the call.** A hidden
   marshal function joined after the caller's, through `WithMarshalers`,
   can record each value's Go type and output offset, then decline so
   stdlib encodes as usual. A pass afterwards applies the verified marks.
   That only works if jsoncolor is the one making the call, or is handed
   something to pass into it.

4. **json/v2's per-call configuration is `Options`.** A palette that
   rides with the call is either an option (D) or a receiver that owns the
   call (B1 and B2). A receiver changes the call shape. An option does
   not.

## How we got there, and the mistakes

### 1. Comparing designs on an implementation that skipped the requirement

The first prototypes of D (`5d3f799`, in `internal/v2`) and A, a color
writer (`8e4a572`), both colored by **token**: stdlib encoded, then a
scanner colored the bytes. Times and byte slices got the `String` color
in both. Preserving v1's type colors had already been decided, but the
prototypes deferred it as engine work.

With type colors missing from both, the comparison came down to things
where A looked better. It streams, it colors stdlib's own output and
`jsontext.Encoder` output, it never makes stdlib panic, and buffered A
beat D by 5 to 13% in the benchmarks. A became the public preview
(`a9defcf`).

**Mistake:** we ranked designs on a dimension where they differed while
ignoring the one requirement that separates them. The benchmarks
measured designs that did not yet do the job.

### 2. Treating color as a property of the destination

A's model is appealing: color is about the terminal, and the terminal
is the destination, so wrap the destination. That model is right for
tokens and wrong for types. A separate-module check made the gap
concrete. With distinct `Time` and `String` colors, v1 colored a
`time.Time` and an identical string differently. The A preview and stdlib
through the writer colored both as strings. `Bytes` and `TextMarshaler`
colors were lost the same way.

**Mistake:** we asked "where do the bytes go?" before "where does the Go
type exist?"

### 3. Patching the writer to see types

The next step (`92eeaef`, branch `neilotoole/jsoncolor-jsonv2-time-color`)
had `jsoncolor/v2.MarshalWrite` recognize a `*ColorWriter` passed
directly, encode with a type-recording hook, and color times correctly.
It worked, and a runnable example showed magenta times beside green
strings.

But it only worked for that exact call shape. Wrap the writer in
`bufio.Writer` or `io.MultiWriter` and the detection fails silently: the
output is still colored, but times turn back into strings. Calling
stdlib's `MarshalWrite` with the same writer never had type colors at
all.

**Mistake:** we smuggled call-time information through a destination
type check. The colors then depended on how the caller assembled its
writers, a fact the caller cannot see.

### 4. Fixing type colors by giving up the goal

Seeing that the palette must come with the call, we recommended Option
C: a `ColorMarshaler` that owns the call (B1), plus the writer for
token streams (`2404ad4`, branch `neilotoole/jsoncolor-jsonv2-option-c`):

```go
m := json.NewColorMarshaler(palette)
err := m.MarshalWrite(w, v, opts...)
```

It got everything right on type colors: byte-identical output to v1's
encoder, compact and indented, through any wrapped writer. But it
changes every colored call from `json.MarshalWrite(...)` to
`m.MarshalWrite(...)`. That is not a drop-in replacement for json/v2,
which was the primary goal. We had ranked D's failure mode, a panic when
a `WithColors` option list reaches stdlib, above the goal itself.

We also first described the choice as "an explicit type-aware encoder",
which read like B2 and had to be explained again.

**Mistake:** we ranked secondary safety properties above the primary
requirement, and did not state the ranking, so the trade went
unexamined.

### 5. Examples that avoided the hard case

The examples imported only `jsoncolor/v2`. That made every snippet look
fine and never tested the claim of compatibility with stdlib. When the
maintainer asked for an example importing both packages and colorizing
`jsonv2.Marshal`, the only honest answer took two steps, an encode then
a token pass, and the time came out green like the string. Running that
example exposed the problem in a way prose had not.

**Mistake:** we never wrote the example a skeptical user would write
first, with stdlib and jsoncolor side by side.

## Why D, and what D still costs

D keeps every json/v2 signature. Uncolored calls forward to stdlib
unchanged, and colored calls go through jsoncolor, which sees the Go
values and applies v1's type colors. Because the types are stdlib's own,
options, marshalers, and errors move freely between the packages. The
type-recording hooks, their verification, and the v1 parity test built
for Option C move to D's `Marshal` and `MarshalWrite` without change.

The cost is a shared option list. An option list containing `WithColors`
makes stdlib panic, because stdlib panics on option types it doesn't
know. Two responses:

- **Document it.** The panic is loud, not silent. It occurs only when one
  option list goes to both packages. Keep `WithColors` out of shared
  lists. This is the starting point.
- **Carry the palette in an option slot stdlib already accepts**, such as
  a jsoncolor marker in the `WithUnmarshalers` slot, which `Marshal`
  ignores. Stdlib would then write plain JSON, which is correct. The
  catch is that `WithColors` would silently replace any unmarshalers
  earlier in the same list. That is worse than a panic, so this waits for
  evidence that shared lists are common.

The color writer stays for the one case D cannot cover: output a caller's
own `jsontext.Encoder` writes token by token. It colors by token, and its
documentation says so.

## For the next person asked this question

1. **Write the parity test first.** Encode a `time.Time` next to a string
   holding the same text, with distinct `Time` and `String` colors.
   Compare against v1. Any design that fails this test is out, whatever
   its benchmarks say.
2. **Find where the Go type exists before deciding where the color goes.**
   Color by type can be applied only where the type is known: inside
   encoding.
3. **Write the side-by-side example early**: stdlib imported as `jsonv2`,
   jsoncolor as `jsoncolor`, the same options passed to both. If the
   colored call doesn't look like the plain one, the design isn't
   drop-in.
4. **Rank the requirements in writing.** Here: v1 color parity and
   drop-in call shape first, then failure modes, then speed.
5. **Don't benchmark a design that doesn't yet meet the requirements.**
   The prototype numbers that favored A measured designs without type
   colors.

## References

| Commit | Branch | What it was |
|---|---|---|
| `5d3f799` | `neilotoole/jsoncolor-jsonv2` | D prototype with token colors |
| `8e4a572` | `neilotoole/jsoncolor-jsonv2-option-a` | A prototype with token colors |
| `a9defcf` | `neilotoole/jsoncolor-jsonv2-public-api` | Public A preview and benchmarks |
| `92eeaef` | `neilotoole/jsoncolor-jsonv2-time-color` | Type-aware time colors through a directly passed writer |
| `2404ad4` | `neilotoole/jsoncolor-jsonv2-option-c` | Option C: `ColorMarshaler` and token writer, with v1 parity |
| `d585d73` | `neilotoole/jsoncolor-jsonv2-option-c` | Stdlib interop tests and example |
