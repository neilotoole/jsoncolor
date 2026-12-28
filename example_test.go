package jsoncolor_test

import (
	"fmt"
	"os"

	"github.com/fatih/color"
	"github.com/neilotoole/jsoncolor/colors"
	"github.com/neilotoole/jsoncolor/helper/fatihcolor"

	"github.com/mattn/go-colorable"
	json "github.com/neilotoole/jsoncolor"
)

// ExampleEncoder shows use of neilotoole/jsoncolor Encoder.
func ExampleEncoder() {
	var enc *json.Encoder

	// IsColorTerminal reports false when stdout is not a terminal,
	// e.g. when piped or redirected, or in an IDE run console.
	if json.IsColorTerminal(os.Stdout) {
		// Safe to use color
		out := colorable.NewColorable(os.Stdout) // needed for Windows
		enc = json.NewEncoder(out)

		// DefaultPalette are similar to jq
		clrs := json.DefaultPalette()

		// Change some values, just for fun
		clrs.Bool = colors.SGR(36)   // Change the bool color to cyan
		clrs.String = colors.Color{} // Disable the string color

		enc.SetPalette(clrs)
	} else {
		// Can't use color; but the encoder will still work
		enc = json.NewEncoder(os.Stdout)
	}

	m := map[string]any{
		"a": 1,
		"b": true,
		"c": "hello",
	}

	if err := enc.Encode(m); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
}

// Example_fatihColor shows use of the fatihcolor helper package
// with jsoncolor.
func Example_fatihColor() {
	var enc *json.Encoder

	// IsColorTerminal reports false when stdout is not a terminal,
	// e.g. when piped or redirected, or in an IDE run console.
	if json.IsColorTerminal(os.Stdout) {
		out := colorable.NewColorable(os.Stdout)
		enc = json.NewEncoder(out)

		fclrs := fatihcolor.DefaultColors()

		// Change some values, just for fun
		fclrs.Number = color.New(color.FgBlue)
		fclrs.String = color.New(color.FgCyan)

		clrs := fatihcolor.ToCoreColors(fclrs)
		enc.SetPalette(clrs)
	} else {
		enc = json.NewEncoder(os.Stdout)
	}
	enc.SetIndent("", "  ")

	m := map[string]any{
		"a": 1,
		"b": true,
		"c": "hello",
	}

	if err := enc.Encode(m); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
}
