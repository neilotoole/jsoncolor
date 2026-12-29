package json

import "github.com/neilotoole/jsoncolor/colors"

// Color is the color of one kind of token: what is written before it and
// what is written after. The zero Color leaves the token plain. Make one
// with [colors.SGR] or [colors.Raw].
type Color = colors.Color

// Palette has the color for each kind of token. It is the same type as the
// root package's jsoncolor.Palette, so one palette works in both. Brackets,
// Braces, Comma and Colon fall back to Punc when unset, and TextMarshaler to
// String. A *Palette is itself the option that [WithPalette] returns.
type Palette = colors.Palette

// DefaultPalette returns a new palette, the default one. Its colors largely
// follow jq's.
func DefaultPalette() *Palette { return colors.Default() }

// enabled reports whether p has any color.
func enabled(p *Palette) bool {
	if p == nil {
		return false
	}
	for _, color := range [...]Color{
		p.Null, p.Bool, p.Number, p.String, p.Key, p.Bytes, p.Time, p.Punc,
		p.Brackets, p.Braces, p.Comma, p.Colon, p.TextMarshaler,
	} {
		if !color.IsZero() {
			return true
		}
	}
	return false
}
