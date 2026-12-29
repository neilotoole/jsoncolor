# Coloring encoding/json/v2 output, and a small stdlib change it needs

- **Date:** 2026-12-12
- **Project:** [`github.com/neilotoole/jsoncolor`](https://github.com/neilotoole/jsoncolor)
- **Status:** draft, shared for review before proposing anything to the
  Go team

## Summary

- `jsoncolor` is a drop-in replacement for `encoding/json` that colors
  its output for terminals. Some colors depend on the **Go type** of a
  value, not just its JSON token: a `time.Time` and a string with the
  same text print in different colors.
- For an `encoding/json/v2` counterpart, the only design that is both
  drop-in and keeps those colors passes the palette as an **option**:
  `jsoncolor2.Marshal(v, opts, jsoncolor2.WithColors(p))`.
- The snag: `encoding/json/v2` panics on any option declared in another
  package, so `WithColors` cannot go in an option list shared with
  stdlib.
- The proposed fix: stdlib **keeps** such options, **ignores** them when
  encoding and decoding, and lets **`GetOption`** find them. No API
  changes; only an undocumented panic goes away. Several small proofs of
  concept pass stdlib's tests.
- Feedback wanted before filing an issue.

## Background

### `jsoncolor`

`jsoncolor` has `encoding/json`'s API, plus a palette on the `Encoder`:

```go
enc := jsoncolor.NewEncoder(os.Stdout)
enc.SetIndent("", "  ")
enc.SetColors(jsoncolor.DefaultColors())
err := enc.Encode(v)
```

A palette (`*jsoncolor.Colors`) holds one ANSI prefix per kind of output.
Most fields are chosen by JSON token: `Key`, `String`, `Number`, `Bool`,
`Null`, and punctuation. Today three are chosen by Go type: `Time` for a
`time.Time`, `Bytes` for a `[]byte`, and `TextMarshaler` for a value
written by its `MarshalText` or `AppendText` method. The set is open:
`jsoncolor` could add `time.Duration`, or let callers color their own
types through a hook.

### encoding/json/v2

`encoding/json/v2` has no `Encoder` in its `json` package. Values are
encoded by functions (`Marshal`, `MarshalWrite`, `MarshalEncode`), and
all configuration is per call, through variadic `stdjson2.Options` such as
`jsontext.WithIndent("  ")`. `Options` is a sealed interface, and stdlib
panics on any option type it does not recognize. This work used Go
1.27.4.

## Why the palette must be an option

There were two goals, in order:

1. **Drop-in.** Switching from `encoding/json/v2` means changing the
   import. Colored calls look like plain calls with colors added, and
   options, marshalers, and errors move freely between the packages.
2. **v1 color parity**, including the type-based colors.

The deciding fact: **color by Go type can only be chosen while the value
is being encoded.** Once JSON exists, a `time.Time` and a string holding
the same timestamp are identical bytes:

```json
{"time":"2026-12-12T18:30:00Z","text":"2026-12-12T18:30:00Z"}
```

That rules out every design except one:

- **A color writer**, wrapping the destination, or any pass over finished
  JSON, sees only bytes. It can color by token but not by type.
- **Making stdlib emit color** is impossible: it writes only valid JSON.
  ANSI codes returned by a `WithMarshalers` function are rejected, even
  inside a quoted string (`invalid character '\x1b'`), and a Go string
  containing them is escaped.
- **A configured marshaler** (`m.Marshal(v)`) or **a v1-style
  `Encoder`** keeps type colors, but changes the call shape, so it is not
  drop-in.
- **An option** keeps every json/v2 signature. `jsoncolor` makes the call,
  so it sees the Go values. In v1, configuration lived on the `Encoder`;
  in v2 it lives in the option list. Colors come from `Marshal` and
  `MarshalWrite`; `MarshalEncode` writes to a caller's `jsontext.Encoder`,
  which accepts only valid JSON, so a color writer covers that case.

```go
import (
	"encoding/json/jsontext"
	stdjson2 "encoding/json/v2"

	jsoncolor2 "github.com/neilotoole/jsoncolor/v2"
)

opts := stdjson2.JoinOptions(jsontext.WithIndent("  "), stdjson2.Deterministic(true))
plain, err := stdjson2.Marshal(v, opts)                                      // stdlib
colored, err := jsoncolor2.Marshal(v, opts, jsoncolor2.WithColors(palette)) // colored
```

A prototype of `jsoncolor`'s encoder matched v1's colored output byte for
byte on a test fixture, compact and indented, type-based colors included.

## The snag

```go
layout := stdjson2.JoinOptions(jsontext.WithIndent("  "), jsoncolor2.WithColors(p))
```

On Go 1.27.4 this panics with `unknown option`. So does passing
`WithColors` to `stdjson2.Marshal` or `jsontext.NewEncoder`, or asking
`GetOption` for it.

Adding `WithColors` only at the colored call works today, but only for
code that builds its own option list. A drop-in `jsoncolor/v2` re-exports
stdlib's `JoinOptions`, and code that receives a prejoined list, such as
a CLI's output settings, should be able to pass it to either package.

Removing the panic alone is not enough. `JoinOptions` and
`jsontext.NewEncoder` flatten their arguments into one internal struct,
`jsonopts.Struct`, which has no place for an option stdlib doesn't know.
If stdlib merely skipped it, the palette would be dropped, and
`jsoncolor2.Marshal(v, layout)` would write plain JSON without a sound.

## Proposed change to encoding/json/v2

### Behavior

**Instead of panicking on an option it doesn't recognize, stdlib keeps
it, ignores it when encoding and decoding, and lets `GetOption` find
it.** Only the fallback that panics changes; options stdlib recognizes
today, including go-json-experiment's format-tag marker, work as before.
In detail:

1. **No panic.** `JoinOptions`, `jsontext.NewEncoder` and `NewDecoder`,
   the marshal and unmarshal functions, and `GetOption` accept such an
   option.
2. **Kept.** Joining keeps such options in order, including when a
   joined list is joined again, and never changes an earlier list.
3. **Ignored.** Encoding and decoding behave as if the option were absent.
4. **Found.** `GetOption(opts, setter)` returns the most recent kept
   option of type `T`, the type the setter takes, or the zero `T` and
   `false`. If `T` is an interface, any kept option implementing it
   matches. This works on an encoder's or decoder's `Options()` too.
5. **Nothing else changes.** No type, method set, or exported identifier
   changes. The only public change is documentation.

How `jsoncolor` would use it. Note the setter passed to `GetOption`
takes `*colorsOption`; passing `WithColors`, which takes `*Colors`,
would not find it:

```go
type colorsOption struct {
	stdjson2.Options // Embedding satisfies the sealed interface.
	palette *Colors
}

func WithColors(p *Colors) stdjson2.Options { return &colorsOption{palette: p} }

// paletteOf reads the palette back from any option list.
func paletteOf(opts stdjson2.Options) *Colors {
	o, ok := stdjson2.GetOption(opts, func(o *colorsOption) stdjson2.Options { return o })
	if !ok {
		return nil
	}
	return o.palette
}
```

### Compatibility

The requirement is that no Go program that works today behaves
differently.

- **Only today's panics change.** Every call that succeeds today takes
  the same path, and no exported signature or type changes. A program
  that recovers from the panic would see a difference.
- **The panic is undocumented**, and the change is consistent with the
  documentation, which likens `Options` to "a Go map of option
  properties" and says "Options that do not affect a particular
  operation are ignored".
- **Embedding is ordinary Go.** go-json-experiment's format option, and
  stdlib's own internal copy of it, satisfy `Options` the same way.

Unsealing `Options`, for example `type Options = any`, would be simpler
for `jsoncolor` but is not compatible. Existing type tests change meaning:
`case stdjson2.Options:` would match a string, and with the alias a type
switch with both `case func(any):` and `case func(stdjson2.Options):` no
longer compiles.

### Why this should be accepted

- **The panic protects little.** Because `Options` is sealed, no one
  gets an unknown option by accident; each one is built on purpose by a
  package that wraps json/v2. Stdlib already ignores options that don't
  apply to an operation, such as `WithUnmarshalers` passed to `Marshal`.
- **There's precedent.**
  [CL 788420](https://go.dev/cl/788420) (June 2026,
  [golang/go#79071](https://github.com/golang/go/issues/79071)) changed
  stdlib so that go-json-experiment, which becomes an alias layer over
  stdlib json/v2, as `jsoncolor/v2` would be, can pass its own
  `ExperimentalSupportFormatTag` option through stdlib's calls. That
  change is narrower: one hard-coded method, for the json/v2 authors'
  own module, explicitly temporary, storing one boolean.

### Unoptimized proof of concept

We have several possible implementations, each a small change to
`encoding/json/internal/jsonopts` and `encoding/json/v2`. Against the
Go 1.27.4 source, they pass `go build std` and `go test
encoding/json/...`, and the behavior above was checked with each. None
has been optimized: they trade off a few bytes per option list against
the size of the change. They are deliberately left out of this document,
since the implementation is the Go team's call; they are available on
request.
