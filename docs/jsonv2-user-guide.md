# Using jsoncolor/v2

Use `jsoncolor/v2` to encode values with Go's JSON v2 settings and add
terminal colors with `WithPalette`. Get a palette from
`jsoncolor2.DefaultPalette` or build one with `jsoncolor2.Palette`. It is
the same type as the root package's `jsoncolor.Palette`, so one palette
works with both.

**Development preview.** Use `github.com/neilotoole/jsoncolor/v2` with
Go 1.27 or later. The current color pass buffers each colored value.
[API design](superpowers/specs/2026-12-08-jsonv2-api-design.md#23-palette-rules)

## Write colored JSON to stdout

Pass the writer, value, and formatting options to `MarshalWrite`.
`MarshalWrite` writes the value itself. Add a newline after a successful
write when printing to a terminal. `colors.IsColorTerminal` reports whether
stdout can show color; without a palette, the output is plain.

```go
package main

import (
	"encoding/json/jsontext"
	"fmt"
	"log"
	"os"

	"github.com/neilotoole/jsoncolor/colors"
	jsoncolor2 "github.com/neilotoole/jsoncolor/v2"
)

func main() {
	report := map[string]int{"count": 2}
	var palette *jsoncolor2.Palette // nil: plain output
	if colors.IsColorTerminal(os.Stdout) {
		palette = jsoncolor2.DefaultPalette()
	}
	if err := jsoncolor2.MarshalWrite(os.Stdout, report,
		jsontext.WithIndent("  "),
		jsoncolor2.WithPalette(palette),
	); err != nil {
		log.Fatal(err)
	}
	if _, err := fmt.Fprintln(os.Stdout); err != nil {
		log.Fatal(err)
	}
}
```

## Get colored bytes

Use `Marshal` to get a `[]byte` for display in a CLI or log viewer. To
customize the palette, change fields on the value from `DefaultPalette`
before passing it to `WithPalette`. Make a color with `colors.SGR` from
`github.com/neilotoole/jsoncolor/colors`, which ends it by turning off
only what it turned on, or with `colors.Raw` to give both ends yourself.

```go
func coloredJSON(report any) ([]byte, error) {
	palette := jsoncolor2.DefaultPalette()
	palette.Number = colors.SGR(35) // magenta
	return jsoncolor2.Marshal(report, jsoncolor2.WithPalette(palette))
}
```

## Colors that follow the Go type

Most tokens get the color of their kind, such as `String` for a string.
As in jsoncolor v1, some follow the value's Go type:

- A `time.Time` gets `Time`, a byte slice `Bytes`, and a value written by
  its `MarshalText` or `AppendText` method `TextMarshaler`.
- A number or bool that a field's `string` option quotes, or a number that
  `StringifyNumbers` quotes, gets `Number` or `Bool`.
- An object member name gets `Key`, whatever its Go type.

In the preview, these get `String` instead:

- a number or bool of a named type, such as `type ID int64`, quoted by a
  field's `string` option or by `StringifyNumbers`;
- a byte array, or a byte slice of a named type;
- a time or byte slice with a `format` option that changes its text;
- a text value, time or byte slice in an object, in very large output
  with long member names or deep nesting;
- a value that a `MarshalJSON` method or a marshal function from
  `WithMarshalers` writes, which gets the colors of its tokens.

A string can take a type color that isn't its own in one case: a member
of an embedded fallback map or `jsontext.Value`, written in place of an
empty `omitempty` field with the same name, can take that field's color.

An empty `[]byte` field with `omitempty` and the `string` option, or a
`format` that a byte slice doesn't take, is an error in a colored call,
as it is when it holds bytes. `encoding/json/v2` omits it. And a
`float64` key in a map with interface keys, as in
`map[any]string{1.5: "x"}`, is written as a name in a colored call, where
`encoding/json/v2` reports an error.

[Known limits](superpowers/specs/2026-12-08-jsonv2-api-design.md#44-type-aware-colors-on-stdlib-routes)

## Use plain JSON for files and pipes

Reuse a base bundle of settings and add a palette for terminal output.
This helper uses `io.Writer` from the `io` package. `Deterministic(true)`
sorts map keys.

```go
var reportLayout = jsoncolor2.JoinOptions(jsontext.WithIndent("  "), jsoncolor2.Deterministic(true))

func writeReport(w io.Writer, report any, useColor bool) error {
	var colorOpt jsoncolor2.Options
	if useColor {
		colorOpt = jsoncolor2.WithPalette(jsoncolor2.DefaultPalette())
	}
	return jsoncolor2.MarshalWrite(w, report, reportLayout, colorOpt)
}
```

The last `WithPalette` setting wins. Use `WithPalette(nil)` to clear an
earlier palette. Both `jsoncolor/v2` and stdlib accept `reportLayout`.
On toolchains that support third-party options, `JoinOptions` can also
store the palette with the layout, and
`jsoncolor2.GetOption(layout, jsoncolor2.WithPalette)` reads it back.

On Go 1.27, stdlib panics on any option it doesn't know. So don't pass
`WithPalette` to stdlib's functions, to `jsoncolor2.JoinOptions`, or to
`jsontext.NewEncoder`. `jsoncolor2.GetOption(opts, jsoncolor2.WithPalette)`
panics too, even if `opts` has no palette.

`Unmarshal` reads plain JSON. `MarshalEncode` writes plain JSON to the
caller-owned `*jsontext.Encoder`.

## When encoding fails

A colored call returns stdlib's error. The preview buffers a colored
value, so a colored `MarshalWrite` that fails writes nothing, where stdlib
may have written part of the value. If the writer fails too, you get the
encoding error rather than stdlib's write error. Don't rely on either: the
release is planned to stream, as stdlib does.
