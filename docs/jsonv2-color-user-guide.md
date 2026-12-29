# Using colors with jsoncolor/v2

This guide describes the Option C preview on the retrospective branch.
The current package uses `WithPalette`, with the shared `colors.Palette`. [Option D user guide](jsonv2-user-guide.md)

`github.com/neilotoole/jsoncolor/v2` has the API of Go's `encoding/json/v2`
and adds two ways to color JSON for a terminal:

- **`ColorMarshaler`** encodes Go values as colored JSON. It chooses colors
  from each value's Go type as well as its JSON token, as jsoncolor v1 does.
  A `time.Time` and a string with the same text get different colors. Use
  it for colored output.
- **`ColorWriter`** colors JSON that something else writes, such as
  `encoding/json/v2` or a `jsontext.Encoder`. It sees only JSON text, so it
  colors by token.

The package-level functions, such as `Marshal` and `MarshalWrite`, write
plain JSON, identical to `encoding/json/v2`'s.

**Preview.** Requires Go 1.27 or later, with the `jsonv2` experiment that is
on by default. The prototype encodes each colored value with
`encoding/json/v2`, then colors it, so it is slower than plain encoding.
Try the [runnable example](https://github.com/neilotoole/jsoncolor/blob/d585d73d9186ce0bcd95257733c7e5732196bfdd/examples/v2-colormarshaler/main.go)
from the Option C preview.
[API design and prototype results](superpowers/specs/2026-12-08-jsonv2-api-evidence.md#4-color-api-alternatives-and-prototypes)

## Write colored JSON to stdout

Make a `ColorMarshaler` from a palette, then call its `MarshalWrite`. The
options are the usual JSON v2 options. As in `encoding/json/v2`,
`MarshalWrite` writes no newline after the value.

```go
package main

import (
	"encoding/json/jsontext"
	"fmt"
	"log"
	"os"

	jsoncolor2 "github.com/neilotoole/jsoncolor/v2"
)

func main() {
	report := map[string]int{"count": 2}
	m := jsoncolor2.NewColorMarshaler(jsoncolor2.DefaultColors())
	if err := m.MarshalWrite(os.Stdout, report, jsontext.WithIndent("  ")); err != nil {
		log.Fatal(err)
	}
	fmt.Println()
}
```

## Get colored bytes

`Marshal` returns the colored JSON as a `[]byte`.

```go
func coloredJSON(report any) ([]byte, error) {
	return jsoncolor2.NewColorMarshaler(jsoncolor2.DefaultColors()).Marshal(report)
}
```

## Choose a palette

Start from `DefaultColors` and change fields, or build a `Colors` value
yourself. A `Color` is the ANSI prefix for a token, such as
`jsoncolor2.Color("\x1b[35m")` for magenta. An unset field leaves its tokens
plain, except where the table says otherwise.

| Field | Colors |
|---|---|
| `Key` | Object member names, whatever their Go type |
| `String` | Other strings |
| `Number`, `Bool`, `Null` | Numbers, `true` and `false`, and `null` |
| `Time` | A `time.Time` |
| `Bytes` | A byte slice or byte array, which is written as base64 |
| `TextMarshaler` | A value written by its `MarshalText` or `AppendText` method. When unset, the value uses `String` |
| `Punc` | Punctuation: `[ ] { } , :` |
| `Brackets`, `Braces`, `Comma`, `Colon` | Their punctuation. When unset, it uses `Punc` |

`NewColorMarshaler` copies the palette, so later changes to it have no
effect. A `ColorMarshaler` is safe for concurrent use. Make it once and
reuse it.

The `Time`, `Bytes`, and `TextMarshaler` colors follow the Go type. Here
both strings have the same JSON text, but `time` is magenta and `text` is
green:

```go
stamp := time.Date(2026, time.December, 12, 18, 30, 0, 0, time.UTC)
value := struct {
	Time time.Time `json:"time"`
	Text string    `json:"text"`
}{Time: stamp, Text: stamp.Format(time.RFC3339Nano)}

palette := jsoncolor2.DefaultColors()
palette.Time = jsoncolor2.Color("\x1b[35m")
palette.String = jsoncolor2.Color("\x1b[32m")
b, err := jsoncolor2.NewColorMarshaler(palette).Marshal(value)
```

## Turn color off

A `ColorMarshaler` with a nil palette writes plain JSON, identical to
`encoding/json/v2`'s. Choose the palette, not the call.

```go
var reportLayout = jsoncolor2.JoinOptions(jsontext.WithIndent("  "), jsoncolor2.Deterministic(true))

func writeReport(w io.Writer, report any, useColor bool) error {
	var palette *jsoncolor2.Colors
	if useColor {
		palette = jsoncolor2.DefaultColors()
	}
	return jsoncolor2.NewColorMarshaler(palette).MarshalWrite(w, report, reportLayout)
}
```

## Use alongside encoding/json/v2

Every type in `jsoncolor/v2` is Go's own: `Options`, `Marshalers`,
`MarshalerTo`, `SemanticError`, and the rest are aliases. Import both
packages and mix them freely.

```go
import (
	"encoding/json/jsontext"
	stdjson2 "encoding/json/v2"

	jsoncolor2 "github.com/neilotoole/jsoncolor/v2"
)

// Options built with either package work with both.
layout := stdjson2.JoinOptions(jsontext.WithIndent("  "), stdjson2.Deterministic(true))
if err := stdjson2.MarshalWrite(file, report, layout); err != nil { // Plain, to a file.
	return err
}
return m.MarshalWrite(os.Stdout, report, layout) // Colored, to the terminal.
```

- **Options and marshalers** from `stdjson2`, such as `stdjson2.WithMarshalers`, work
  in a colored call. Options from `jsoncolor/v2` work in a `stdjson2` call, and
  `stdjson2.GetOption` reads them. The palette is not an option, so no option
  list can surprise stdlib.
- **Methods that call `stdjson2`.** A `MarshalJSONTo` method that encodes with
  `stdjson2.MarshalEncode` on the encoder it is given keeps the type colors. A
  `MarshalJSON` method that returns bytes from `stdjson2.Marshal`, and a
  `jsontext.Value`, are already JSON, so they get token colors.
- **Errors** are stdlib's types, so `errors.As(err, new(*stdjson2.SemanticError))`
  works on a `ColorMarshaler`'s errors.
- **Function values.** `m.Marshal` has the type of `stdjson2.Marshal`, and
  `m.MarshalWrite` has the type of `stdjson2.MarshalWrite`, so either can be
  passed where a stdlib function is expected.
- **Stdlib output** can't carry type colors, because `stdjson2` never sees the
  palette. Through a `ColorWriter`, it gets token colors (see below).
- **Colored output is not JSON.** Decode the plain output, not the colored
  bytes.

## Write through a buffered writer

The colors come from the values, not from the destination, so you can wrap
the destination in a `bufio.Writer` or `io.MultiWriter` without changing
them.

```go
out := bufio.NewWriter(os.Stdout)
if err := m.MarshalWrite(out, report); err != nil {
	return err
}
return out.Flush()
```

## When encoding fails

As with `encoding/json/v2`, a failed `MarshalWrite` returns the error, and
the destination may already hold part of the value. If you need all or
nothing, call `Marshal` and write the bytes when it succeeds.

The preview buffers each value, so today it writes nothing on failure.
Don't rely on that: the release is planned to stream, as stdlib does.

## Color JSON from another producer

Use a `ColorWriter` when something else writes the JSON. Wrap the
destination and give the writer to that producer. A nil palette passes
bytes through.

```go
out := jsoncolor2.NewColorWriter(os.Stdout, jsoncolor2.DefaultColors())
if err := stdjson2.MarshalWrite(out, report, jsontext.WithIndent("  ")); err != nil {
	return err
}
_, err := io.WriteString(out, "\n")
return err
```

To stream an array, give the writer to `jsontext.NewEncoder` and encode
each row as it arrives. Each row reaches the terminal before the next is
read.

```go
func writeRows[T any](w io.Writer, rows iter.Seq[T]) error {
	out := jsoncolor2.NewColorWriter(w, jsoncolor2.DefaultColors())
	enc := jsontext.NewEncoder(out, jsontext.WithIndent("  "))
	if err := enc.WriteToken(jsontext.BeginArray); err != nil {
		return err
	}
	for row := range rows {
		if err := jsoncolor2.MarshalEncode(enc, row); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndArray)
}
```

The writer colors by token. A time, byte string, or text value gets the
`String` color, because the writer receives only JSON text. It colors
every other token as a `ColorMarshaler` does.

The writer expects valid JSON, with whitespace between successive values.
An encode error can leave part of a value in the destination. Before
reusing the writer, discard those bytes if you can, and call `Reset()` on
the writer. Start the next value with a fresh or reset `jsontext.Encoder`.

## Moving from jsoncolor v1

| jsoncolor v1 | jsoncolor/v2 |
|---|---|
| `enc := jsoncolor.NewEncoder(w)` and `enc.SetColors(c)` | `m := jsoncolor2.NewColorMarshaler(c)` |
| `enc.SetIndent("", "  ")` | the option `jsontext.WithIndent("  ")` |
| `enc.Encode(v)` | `m.MarshalWrite(w, v, opts...)`, then write `"\n"` |
| map keys sorted by default | the option `jsoncolor2.Deterministic(true)` |
| HTML escaped by default | the option `jsontext.EscapeForHTML(true)` |

For the same palette and value, a `ColorMarshaler` writes the same colors
as v1's encoder. The JSON text follows `encoding/json/v2`, which differs
from v1 in places. For example, a nil slice is written as `[]`, a nil byte
slice as `""`, and a byte array as a base64 string. Use
`jsoncolor2.FormatNilSliceAsNull(true)` for v1's `null`.

## Limits of the preview

- A value written as JSON by user code, such as a `MarshalJSON` method,
  gets token colors, as in v1. A `MarshalJSONTo` method that encodes on the
  encoder it is given keeps the type colors for the values it encodes.
- A marshal function passed with `WithMarshalers` runs first. The JSON it
  writes for a value gets token colors.
- When experimental format tags are enabled, times, byte strings, and text
  values get token colors.
- There is no colored `MarshalEncode`. To color a `jsontext.Encoder`'s
  output, give it a `ColorWriter`.
