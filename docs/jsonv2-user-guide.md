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
