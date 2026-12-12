# Using jsoncolor/v2

Use `jsoncolor/v2` to encode values with Go's JSON v2 settings and add
terminal colors with `WithColors`. Get a palette from the root `jsoncolor`
package.

**Preview.** The examples use the proposed public `/v2` import. To run them
with Go 1.27 or later inside this repository, substitute
`github.com/neilotoole/jsoncolor/internal/v2`. The prototype buffers each
colored value. [API design and prototype results](superpowers/specs/2026-12-08-jsonv2-api-design.md#option-d-in-detail-colors-as-an-option)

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

	"github.com/neilotoole/jsoncolor"
	json "github.com/neilotoole/jsoncolor/v2"
)

func main() {
	report := map[string]int{"count": 2}
	if err := json.MarshalWrite(os.Stdout, report,
		jsontext.WithIndent("  "),
		json.WithColors(jsoncolor.DefaultColors()),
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
	palette := jsoncolor.DefaultColors()
	palette.Number = jsoncolor.Color("\x1b[35m")
	return json.Marshal(report, json.WithColors(palette))
}
```

## Use plain JSON for files and pipes

Reuse a base bundle of settings and add a palette for terminal output.
This helper uses `io.Writer` from the `io` package. `Deterministic(true)`
sorts map keys.

```go
var reportLayout = json.JoinOptions(jsontext.WithIndent("  "), json.Deterministic(true))
var terminalLayout = json.JoinOptions(reportLayout, json.WithColors(jsoncolor.DefaultColors()))

func writeReport(w io.Writer, report any, useColor bool) error {
	opts := reportLayout
	if useColor {
		opts = terminalLayout
	}
	return json.MarshalWrite(w, report, opts)
}
```

The last `WithColors` setting wins. Use `WithColors(nil)` to clear a
palette inherited from a bundle. Keep any bundle containing `WithColors`
in `jsoncolor/v2` calls. Passing it directly to `encoding/json/v2` or
`jsontext.NewEncoder` panics with `unknown option`. Pass plain bundles
such as `reportLayout` to either `jsoncolor/v2` or stdlib.

`Unmarshal` reads plain JSON. For a caller-owned `*jsontext.Encoder`, use
`MarshalEncode` with plain options. The prototype returns an error if you
enable a palette on that call.
