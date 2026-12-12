//go:build goexperiment.jsonv2

package json

import (
	"io"

	"github.com/neilotoole/jsoncolor"
	"github.com/neilotoole/jsoncolor/internal/colorwriter"
)

// Color is the ANSI prefix for a colored token. A zero value leaves the token plain.
type Color = jsoncolor.Color

// Colors is a palette for JSON output.
type Colors = jsoncolor.Colors

// ColorWriter adds terminal colors to JSON written through it. It sees only
// JSON text, so it colors by token: a time or byte string takes the String
// color. Use a [ColorMarshaler] for colors chosen by Go type. The caller
// supplies valid JSON and separates successive values with whitespace.
type ColorWriter = colorwriter.Writer

// DefaultColors returns a new palette that approximates jq's colors.
func DefaultColors() *Colors { return jsoncolor.DefaultColors() }

// NewColorWriter wraps w with a writer that colors JSON tokens. It can be used
// with this package, encoding/json/v2, or a jsontext.Encoder, and colors
// their output the same way. A nil palette passes bytes through unchanged.
func NewColorWriter(w io.Writer, palette *Colors) *ColorWriter {
	return colorwriter.New(w, palette)
}
