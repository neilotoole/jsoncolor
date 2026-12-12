//go:build goexperiment.jsonv2

package json

import (
	"bytes"

	"github.com/neilotoole/jsoncolor"
)

// colorize inserts color codes into a complete stdlib result. It preserves
// whitespace and raw token bytes, including escaped strings.
func colorize(plain []byte, palette *jsoncolor.Colors) ([]byte, error) {
	out := make([]byte, 0, len(plain))
	token := jsoncolor.NewTokenizer(plain)
	remaining := plain
	for token.Next() {
		trimmed := bytes.TrimLeft(remaining, " \t\r\n")
		out = append(out, remaining[:len(remaining)-len(trimmed)]...)
		color := tokenColor(token, palette)
		out = append(out, color...)
		out = append(out, token.Value...)
		if len(color) != 0 {
			out = append(out, "\x1b[0m"...)
		}
		remaining = trimmed[len(token.Value):]
	}
	if token.Err != nil {
		return nil, token.Err
	}
	return append(out, remaining...), nil
}

func tokenColor(token *jsoncolor.Tokenizer, palette *jsoncolor.Colors) jsoncolor.Color {
	if token.Delim != 0 {
		var color jsoncolor.Color
		switch token.Delim {
		case '[', ']':
			color = palette.Brackets
		case '{', '}':
			color = palette.Braces
		case ',':
			color = palette.Comma
		case ':':
			color = palette.Colon
		}
		if len(color) == 0 {
			return palette.Punc
		}
		return color
	}
	switch {
	case token.IsKey:
		return palette.Key
	case token.Value.String():
		return palette.String
	case token.Value.Null():
		return palette.Null
	case token.Value.True(), token.Value.False():
		return palette.Bool
	default:
		return palette.Number
	}
}
