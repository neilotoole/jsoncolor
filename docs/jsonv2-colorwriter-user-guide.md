# Using a JSON color writer

Wrap an `io.Writer` to add terminal colors to the JSON it receives. The
palette lives on the writer, so the same JSON v2 options work for colored
terminal output and plain output to files or pipes.

**Preview.** The examples use the proposed `jsoncolor.NewColorWriter`
constructor. To try them with Go 1.27 or later inside this repository,
import `github.com/neilotoole/jsoncolor/internal/colorwriter` and replace
`jsoncolor.NewColorWriter` with `colorwriter.New`.
[API design and prototype results](superpowers/specs/2026-12-08-jsonv2-api-design.md#option-a-in-detail-a-color-writer)

## Write colored JSON to stdout

Wrap `os.Stdout`, then pass it to Go's `encoding/json/v2.MarshalWrite`.
Write a newline through the same writer after each value to separate
successive values.

```go
package main

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"fmt"
	"log"
	"os"

	"github.com/neilotoole/jsoncolor"
)

func main() {
	report := map[string]int{"count": 2}
	out := jsoncolor.NewColorWriter(os.Stdout, jsoncolor.DefaultColors())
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
prototype colors JSON tokens, so a time encoded as a string uses the
`String` color.

```go
func coloredJSON(report any) ([]byte, error) {
	var buf bytes.Buffer
	palette := jsoncolor.DefaultColors()
	palette.Number = jsoncolor.Color("\x1b[35m")
	if err := json.MarshalWrite(jsoncolor.NewColorWriter(&buf, palette), report); err != nil {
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
		w = jsoncolor.NewColorWriter(w, jsoncolor.DefaultColors())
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
	out := jsoncolor.NewColorWriter(w, jsoncolor.DefaultColors())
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
