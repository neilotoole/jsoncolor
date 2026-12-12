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
// compatible with encoding/json/v2; that will come in a later release. Built
// with GOEXPERIMENT=nojsonv2, it keeps encoding/json's default behavior rather
// than encoding/json's older behavior in that mode, except where the standard
// library's own types differ there: json/v2's MarshalJSONTo and
// UnmarshalJSONFrom methods don't exist, including json.Number's, and
// RawMessage is not an alias of jsontext.Value. Compact, HTMLEscape and Indent
// call encoding/json's.
//
// jsoncolor is layered onto a fork of github.com/segmentio/encoding/json; see
// SEGMENTIO_README.md for the upstream package's documentation.
package jsoncolor

// Colors specifies colorization of JSON output. Each field
// is a Color, which is simply the bytes of the terminal color code.
//
// Each field supplies only the prefix for its token class; the encoder always
// closes a colorized token with the fixed ANSI reset "\x1b[0m". See [Color]
// for what that means when jsoncolor output is nested inside styled output.
type Colors struct {
	// Null is the color for JSON nil.
	Null Color

	// Bool is the color for boolean values.
	Bool Color

	// Number is the color for number values.
	Number Color

	// String is the color for string values.
	String Color

	// Key is the color for JSON keys.
	Key Color

	// Bytes is the color for byte data.
	Bytes Color

	// Time is the color for datetime values.
	Time Color

	// Punc is the color for JSON punctuation: the structural
	// characters [ ] { } , and : .
	//
	// Punc acts as the fallback color for all punctuation. The more
	// specific fields below (Brackets, Braces, Comma, Colon) override
	// Punc for their respective characters; when one of those fields is
	// the zero value (unset), the encoder falls back to Punc. Therefore
	// code that sets only Punc continues to colorize all punctuation
	// exactly as before.
	//
	// Note that the structural double-quote characters that delimit JSON
	// strings and keys are not controlled by Punc; they are colored by
	// the String and Key fields respectively.
	Punc Color

	// Brackets is the color for array bracket punctuation: [ and ] .
	// When unset (the zero value), it falls back to Punc.
	Brackets Color

	// Braces is the color for object brace punctuation: { and } .
	// When unset (the zero value), it falls back to Punc.
	Braces Color

	// Comma is the color for the comma punctuation that separates
	// array elements and object members: , .
	// When unset (the zero value), it falls back to Punc.
	Comma Color

	// Colon is the color for the colon punctuation that separates
	// object keys from their values: : .
	// When unset (the zero value), it falls back to Punc.
	Colon Color

	// TextMarshaler is the color for values encoded through their
	// encoding.TextMarshaler or encoding.TextAppender method. Map keys
	// written through those methods are colored by Key, like other keys.
	// When unset (the zero value), it falls back to String.
	TextMarshaler Color
}

// appendNull appends a colorized "null" to b.
func (c *Colors) appendNull(b []byte) []byte {
	if c == nil || len(c.Null) == 0 {
		return append(b, "null"...)
	}

	b = append(b, c.Null...)
	b = append(b, "null"...)
	return append(b, ansiReset...)
}

// appendBool appends the colorized bool v to b.
func (c *Colors) appendBool(b []byte, v bool) []byte {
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
func (c *Colors) appendInt64(b []byte, v int64) []byte {
	if c == nil || len(c.Number) == 0 {
		return appendInt(b, v)
	}

	b = append(b, c.Number...)
	b = appendInt(b, v)
	return append(b, ansiReset...)
}

// appendUint64 appends the colorized uint64 v to b.
func (c *Colors) appendUint64(b []byte, v uint64) []byte {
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
func (c *Colors) appendPunc(b []byte, v byte) []byte {
	if c == nil {
		return append(b, v)
	}

	clr := c.puncColor(v)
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
func (c *Colors) puncColor(v byte) Color {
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
func (c *Colors) textMarshalerColor() Color {
	if len(c.TextMarshaler) == 0 {
		return c.String
	}
	return c.TextMarshaler
}

// Color is used to render terminal colors. In effect, Color is
// the bytes of the ANSI prefix code. The zero value is valid (results in
// no colorization). When Color is non-zero, the encoder writes the prefix,
// then the actual value, then the ANSI reset code.
//
// Example value:
//
//	number := Color("\x1b[36m")
//
// Color is the prefix only: there is no mechanism for a caller to supply a
// closer. Every colorized token is closed with the fixed sequence "\x1b[0m"
// (SGR 0), which resets every terminal attribute, not merely those that the
// prefix set. No attribute can leak out of a token, which is why this is the
// default, but it does mean that jsoncolor output is not safe to nest inside
// an already-styled region: the first colorized token clears the ambient
// styling, and it stays cleared for the remainder of the output.
//
// So, writing colorized JSON into a line that carries a background color, or
// into a TUI panel with an inherited style, drops that style at the first
// token. A caller needing the surrounding style preserved must re-apply it
// after encoding, or write the JSON outside the styled region.
type Color []byte

// ansiReset is the ANSI ansiReset escape code.
const ansiReset = "\x1b[0m"

// DefaultColors returns the default Colors configuration.
// These colors largely follow jq's default colorization,
// with some deviation.
func DefaultColors() *Colors {
	return &Colors{
		Null:   Color("\x1b[2m"),
		Bool:   Color("\x1b[1m"),
		Number: Color("\x1b[36m"),
		String: Color("\x1b[32m"),
		Key:    Color("\x1b[34;1m"),
		Bytes:  Color("\x1b[2m"),
		Time:   Color("\x1b[32;2m"),
		Punc:   Color{}, // No colorization
		// The granular punctuation fields (Brackets, Braces, Comma,
		// Colon) are intentionally left as the zero value so that they
		// fall back to Punc, preserving the default (uncolored)
		// punctuation behavior.
		TextMarshaler: Color("\x1b[32m"), // Same as String
	}
}
