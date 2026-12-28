# Using jsoncolor/v2

Use `jsoncolor/v2` to encode values with Go's JSON v2 settings and add
terminal colors with `WithColors`. Get a palette from `jsoncolor2.DefaultColors`
or build one with `jsoncolor2.Colors`.

**Development preview.** Use `github.com/neilotoole/jsoncolor/v2` with
Go 1.27 or later. The current color pass buffers each colored value.
[API design](superpowers/specs/2026-12-08-jsonv2-api-design.md#how-colors-are-requested-an-option)

## Write colored JSON to stdout

Pass the writer, value, and formatting options to `MarshalWrite`.
`MarshalWrite` writes the value itself. Add a newline after a successful
write when printing to a terminal.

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
	if err := jsoncolor2.MarshalWrite(os.Stdout, report,
		jsontext.WithIndent("  "),
		jsoncolor2.WithColors(jsoncolor2.DefaultColors()),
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
customize the palette, change fields on the value from `DefaultColors`
before passing it to `WithColors`.

```go
func coloredJSON(report any) ([]byte, error) {
	palette := jsoncolor2.DefaultColors()
	palette.Number = jsoncolor2.Color("\x1b[35m")
	return jsoncolor2.Marshal(report, jsoncolor2.WithColors(palette))
}
```

## Use plain JSON for files and pipes

Reuse a base bundle of settings and add a palette for terminal output.
This helper uses `io.Writer` from the `io` package. `Deterministic(true)`
sorts map keys.

```go
var reportLayout = jsoncolor2.JoinOptions(jsontext.WithIndent("  "), jsoncolor2.Deterministic(true))

func writeReport(w io.Writer, report any, useColor bool) error {
	var colorOpt jsoncolor2.Options
	if useColor {
		colorOpt = jsoncolor2.WithColors(jsoncolor2.DefaultColors())
	}
	return jsoncolor2.MarshalWrite(w, report, reportLayout, colorOpt)
}
```

The last `WithColors` setting wins. Use `WithColors(nil)` to clear an
earlier palette. Both `jsoncolor/v2` and stdlib accept `reportLayout`.
On toolchains that support third-party options, `JoinOptions` can also
store the palette with the layout, and
`jsoncolor2.GetOption(layout, jsoncolor2.WithColors)` reads it back.

`Unmarshal` reads plain JSON. `MarshalEncode` writes plain JSON to the
caller-owned `*jsontext.Encoder`.
