# Using a JSON color writer

Wrap an `io.Writer` to add terminal colors to the JSON it receives. The
palette lives on the writer, so the same JSON v2 options work for colored
terminal output and plain output to files or pipes.

The `github.com/neilotoole/jsoncolor/v2` package supplies the writer and
palettes. Its preview forwards encoding and decoding to Go's JSON v2
packages. Try the [runnable example](../examples/v2-colorwriter/main.go)
with Go 1.27 or later. [API design and prototype results](superpowers/specs/2026-12-08-jsonv2-api-design.md#option-a-in-detail-a-color-writer)

## Write colored JSON to stdout

Wrap `os.Stdout`, then pass the writer to `MarshalWrite` from either
`jsoncolor/v2` or Go's `encoding/json/v2`.
Write a newline through the same writer after each value to separate
successive values.

```go
package main

import (
	"encoding/json/jsontext"
	"fmt"
	"log"
	"os"

	json "github.com/neilotoole/jsoncolor/v2"
)

func main() {
	report := map[string]int{"count": 2}
	out := json.NewColorWriter(os.Stdout, json.DefaultColors())
	if err := json.MarshalWrite(out, report, jsontext.WithIndent("  ")); err != nil {
		log.Fatal(err)
	}
	if _, err := fmt.Fprintln(out); err != nil {
		log.Fatal(err)
	}
}
```

## Get colored bytes

Wrap a `bytes.Buffer` to collect colored output for display. Customize the
palette by changing fields on the value returned by `DefaultColors`. The
standalone writer colors JSON tokens. A direct `ColorWriter` passed to
`jsoncolor/v2.MarshalWrite` also uses the `Time` color for `time.Time`
values in the standard timestamp format. See the [time-color example](../examples/v2-time-color/main.go)
for a time and an ordinary string with identical JSON bytes. Preserving
v1's type-aware palette choices is a [release requirement](superpowers/specs/2026-12-08-jsonv2-api-design.md#type-aware-color-requirement).

```go
func coloredJSON(report any) ([]byte, error) {
	var buf bytes.Buffer
	palette := json.DefaultColors()
	palette.Number = json.Color("\x1b[35m")
	if err := json.MarshalWrite(json.NewColorWriter(&buf, palette), report); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
```

## Choose color per destination

Wrap the writer when the caller requests color. Pass the original writer
to `MarshalWrite` for plain JSON. A nil palette also passes bytes through.
The same options work with `jsoncolor/v2` and stdlib.

```go
var reportLayout = json.JoinOptions(jsontext.WithIndent("  "), json.Deterministic(true))

func writeReport(w io.Writer, report any, useColor bool) error {
	if useColor {
		w = json.NewColorWriter(w, json.DefaultColors())
	}
	return json.MarshalWrite(w, report, reportLayout)
}
```

## Stream a colored array

Give the color writer to `jsontext.NewEncoder` and encode each row as it
arrives. The helper uses `io.Writer` and `iter.Seq` from Go's `io` and
`iter` packages.

```go
func writeRows[T any](w io.Writer, rows iter.Seq[T]) error {
	out := json.NewColorWriter(w, json.DefaultColors())
	enc := jsontext.NewEncoder(out, jsontext.WithIndent("  "))
	if err := enc.WriteToken(jsontext.BeginArray); err != nil {
		return err
	}
	for row := range rows {
		if err := json.MarshalEncode(enc, row); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndArray)
}
```

An encode error can leave part of the value in the destination. Before
reusing the color writer, discard those bytes if you control the buffer
and call `Reset()` on the writer to clear its state. Start the next value
with a fresh or reset `jsontext.Encoder`.
