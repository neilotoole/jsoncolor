//go:build goexperiment.jsonv2

package json

import "github.com/neilotoole/jsoncolor"

// Color is the ANSI prefix for a colored token. A zero value leaves the token plain.
type Color []byte

type options = Options

// Colors is a palette for JSON output. Brackets, Braces, Comma, and Colon
// fall back to Punc when unset. TextMarshaler falls back to String.
type Colors struct {
	options

	Null, Bool, Number, String, Key, Bytes, Time        Color
	Punc, Brackets, Braces, Comma, Colon, TextMarshaler Color
}

// DefaultColors returns a new palette that approximates jq's colors.
func DefaultColors() *Colors {
	p := jsoncolor.DefaultColors()
	return &Colors{
		Null: Color(p.Null), Bool: Color(p.Bool), Number: Color(p.Number),
		String: Color(p.String), Key: Color(p.Key), Bytes: Color(p.Bytes), Time: Color(p.Time),
		Punc: Color(p.Punc), Brackets: Color(p.Brackets), Braces: Color(p.Braces),
		Comma: Color(p.Comma), Colon: Color(p.Colon), TextMarshaler: Color(p.TextMarshaler),
	}
}

func (p *Colors) enabled() bool {
	if p == nil {
		return false
	}
	for _, color := range [...]Color{
		p.Null, p.Bool, p.Number, p.String, p.Key, p.Bytes, p.Time, p.Punc,
		p.Brackets, p.Braces, p.Comma, p.Colon, p.TextMarshaler,
	} {
		if len(color) > 0 {
			return true
		}
	}
	return false
}

// writerPalette adapts the v2 palette to the existing internal color pass.
func (p *Colors) writerPalette() *jsoncolor.Colors {
	return &jsoncolor.Colors{
		Null: jsoncolor.Color(p.Null), Bool: jsoncolor.Color(p.Bool), Number: jsoncolor.Color(p.Number),
		String: jsoncolor.Color(p.String), Key: jsoncolor.Color(p.Key), Bytes: jsoncolor.Color(p.Bytes), Time: jsoncolor.Color(p.Time),
		Punc: jsoncolor.Color(p.Punc), Brackets: jsoncolor.Color(p.Brackets), Braces: jsoncolor.Color(p.Braces),
		Comma: jsoncolor.Color(p.Comma), Colon: jsoncolor.Color(p.Colon), TextMarshaler: jsoncolor.Color(p.TextMarshaler),
	}
}
