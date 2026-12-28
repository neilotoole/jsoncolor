// Package jsoncolor is a drop-in replacement for the standard library's
// encoding/json that emits colorized (and optionally indented) JSON.
//
// It is aimed at command-line tools that want jq-style colored output.
// Colorization and indentation are performed inline in the encoder, which makes
// it considerably faster than indenting via the standard library's json.Indent.
//
// The API mirrors encoding/json: use [NewEncoder] with [Encoder.Encode], or the
// package-level [Marshal] and [MarshalIndent] functions, exactly as you would
// with the standard library. To enable color, construct a [Colors] value (or use
// [DefaultColors], which approximates jq's palette) and call [Encoder.SetColors].
// A nil or zero-value [Colors] disables colorization, so jsoncolor remains a
// faithful drop-in when color is not desired.
//
// jsoncolor tracks Go 1.27's encoding/json. It does not yet implement an API
// compatible with encoding/json/v2; that will come in a later release. It
// needs the encoding/json/v2 package, so it doesn't build with
// GOEXPERIMENT=nojsonv2. Compact, HTMLEscape and Indent call encoding/json's.
//
// jsoncolor is layered onto a fork of github.com/segmentio/encoding/json; see
// SEGMENTIO_README.md for the upstream package's documentation.
package jsoncolor

import "github.com/neilotoole/jsoncolor/colors"

// Colors is the palette for colored JSON output, which [Encoder.SetColors]
// and [Append] take. See [colors.Colors].
type Colors = colors.Colors

// Color is the color of one kind of token in a [Colors]. The zero value is
// no color. See [colors.Color].
type Color = colors.Color

// DefaultColors returns a new palette with the default colors, which largely
// follow jq's. See [colors.Default].
func DefaultColors() *Colors { return colors.Default() }

// ansiReset is the ANSI ansiReset escape code.
const ansiReset = "\x1b[0m"

// appendNull appends a colorized "null" to b.
func appendNull(b []byte, c *Colors) []byte {
	if c == nil || len(c.Null) == 0 {
		return append(b, "null"...)
	}

	b = append(b, c.Null...)
	b = append(b, "null"...)
	return append(b, ansiReset...)
}

// appendBool appends the colorized bool v to b.
func appendBool(b []byte, c *Colors, v bool) []byte {
	if c == nil || len(c.Bool) == 0 {
		if v {
			return append(b, "true"...)
		}

		return append(b, "false"...)
	}

	b = append(b, c.Bool...)
	if v {
		b = append(b, "true"...)
	} else {
		b = append(b, "false"...)
	}

	return append(b, ansiReset...)
}

// appendInt64 appends the colorized int64 v to b.
func appendInt64(b []byte, c *Colors, v int64) []byte {
	if c == nil || len(c.Number) == 0 {
		return appendInt(b, v)
	}

	b = append(b, c.Number...)
	b = appendInt(b, v)
	return append(b, ansiReset...)
}

// appendUint64 appends the colorized uint64 v to b.
func appendUint64(b []byte, c *Colors, v uint64) []byte {
	if c == nil || len(c.Number) == 0 {
		return appendUint(b, v)
	}

	b = append(b, c.Number...)
	b = appendUint(b, v)
	return append(b, ansiReset...)
}

// appendPunc appends the colorized punctuation mark v to b. The color is
// chosen by puncColor, which selects the granular field corresponding to v
// (Brackets, Braces, Comma, Colon), falling back to Punc when that field is
// unset.
//
// It's written to stay within the compiler's inlining budget: v is a constant
// where it's called, so inlined, the choice of field costs nothing.
func appendPunc(b []byte, c *Colors, v byte) []byte {
	var clr Color
	if c != nil {
		clr = puncColor(c, v)
	}
	if len(clr) == 0 {
		return append(b, v)
	}

	b = append(b, clr...)
	b = append(b, v)
	return append(b, ansiReset...)
}

// puncColor returns the Color to use for punctuation mark v. It selects the
// granular field that governs v: Brackets for [ and ], Braces for { and },
// Comma for , and Colon for : . When the selected granular field is the zero
// value (unset), it falls back to Punc. This preserves backward compatibility
// for callers that set only Punc.
func puncColor(c *Colors, v byte) Color {
	var clr Color
	switch v {
	case '[', ']':
		clr = c.Brackets
	case '{', '}':
		clr = c.Braces
	case ',':
		clr = c.Comma
	case ':':
		clr = c.Colon
	}

	if len(clr) == 0 {
		return c.Punc
	}
	return clr
}

// textMarshalerColor returns the Color to use for values encoded through
// MarshalText or AppendText. When TextMarshaler is the zero value (unset), it
// falls back to String. This preserves backward compatibility for callers
// written before TextMarshaler was added to Colors.
func textMarshalerColor(c *Colors) Color {
	if len(c.TextMarshaler) == 0 {
		return c.String
	}
	return c.TextMarshaler
}
