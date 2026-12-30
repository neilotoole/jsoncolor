// Package jsoncolor is a drop-in replacement for the standard library's
// encoding/json that emits colorized (and optionally indented) JSON.
//
// It is aimed at command-line tools that want jq-style colored output.
// Colorization and indentation are performed inline in the encoder, which makes
// it considerably faster than indenting via the standard library's json.Indent.
//
// The API mirrors encoding/json: use [NewEncoder] with [Encoder.Encode], or the
// package-level [Marshal] and [MarshalIndent] functions, exactly as you would
// with the standard library. To enable color, construct a [Palette] value (or use
// [DefaultPalette], which approximates jq's palette) and call [Encoder.SetPalette].
// A nil or zero-value [Palette] disables colorization, so jsoncolor remains a
// faithful drop-in when color is not desired.
//
// jsoncolor tracks Go 1.27's encoding/json. For the encoding/json/v2 API, use
// [github.com/neilotoole/jsoncolor/v2], a development preview, which takes the
// same [Palette]. Both need the encoding/json/v2 package, so they don't build
// with GOEXPERIMENT=nojsonv2. Compact, HTMLEscape and Indent call
// encoding/json's.
//
// jsoncolor is layered onto a fork of github.com/segmentio/encoding/json; see
// SEGMENTIO_README.md for the upstream package's documentation.
package jsoncolor

import (
	"github.com/neilotoole/jsoncolor/colors"
)

// Palette has the color for each kind of token in JSON output.
// [Encoder.SetPalette] and [Append] take one. See [colors.Palette].
type Palette = colors.Palette

// Color is the color of one kind of token in a [Palette]. The zero value is
// no color. See [colors.Color].
type Color = colors.Color

// DefaultPalette returns a new palette with the default colors, which largely
// follow jq's. See [colors.Default].
func DefaultPalette() *Palette { return colors.Default() }

// appendSuffix appends suffix, a color's, to b. Appending a constant is
// faster, so the most common one is.
func appendSuffix(b []byte, suffix string) []byte {
	if suffix == colors.Reset {
		return append(b, colors.Reset...)
	}
	return append(b, suffix...)
}

// appendNull appends a colorized "null" to b.
func appendNull(b []byte, c *Palette) []byte {
	if c == nil || c.Null.IsZero() {
		return append(b, "null"...)
	}

	b = append(b, c.Null.Prefix()...)
	b = append(b, "null"...)
	return appendSuffix(b, c.Null.Suffix())
}

// appendBool appends the colorized bool v to b.
func appendBool(b []byte, c *Palette, v bool) []byte {
	if c == nil || c.Bool.IsZero() {
		if v {
			return append(b, "true"...)
		}

		return append(b, "false"...)
	}

	b = append(b, c.Bool.Prefix()...)
	if v {
		b = append(b, "true"...)
	} else {
		b = append(b, "false"...)
	}

	return appendSuffix(b, c.Bool.Suffix())
}

// appendInt64 appends the colorized int64 v to b.
func appendInt64(b []byte, c *Palette, v int64) []byte {
	if c == nil || c.Number.IsZero() {
		return appendInt(b, v)
	}

	b = append(b, c.Number.Prefix()...)
	b = appendInt(b, v)
	return appendSuffix(b, c.Number.Suffix())
}

// appendUint64 appends the colorized uint64 v to b.
func appendUint64(b []byte, c *Palette, v uint64) []byte {
	if c == nil || c.Number.IsZero() {
		return appendUint(b, v)
	}

	b = append(b, c.Number.Prefix()...)
	b = appendUint(b, v)
	return appendSuffix(b, c.Number.Suffix())
}

// puncMarks holds each punctuation mark with its color: the color's prefix,
// the mark and the color's suffix, ready to be written with one append. The
// zero value is ready for use. It is reused from one call to the next, since
// making the marks takes longer than encoding a small value.
type puncMarks struct {
	clrs  [5]colorText // What marks was made from: see use.
	marks [8][]byte    // By puncIndex.
}

// colorText is a copy of the text of a Color. A Color's own strings can't be
// kept to compare with: if they were decoded with DontCopyString, they change
// once their memory is used again.
type colorText struct{ prefix, suffix []byte }

// is reports whether t has the text of c.
func (t *colorText) is(c *Color) bool {
	return equalText(t.prefix, c.Prefix()) && equalText(t.suffix, c.Suffix())
}

// equalText reports whether b and s are the same. Most colors of punctuation
// are unset, and for those it spares a call to compare them.
func equalText(b []byte, s string) bool {
	return len(b) == len(s) && (s == "" || string(b) == s)
}

// colorsPunc reports whether c colors any punctuation mark.
func colorsPunc(c *Palette) bool {
	return c != nil && (!c.Punc.IsZero() || !c.Brackets.IsZero() || !c.Braces.IsZero() ||
		!c.Comma.IsZero() || !c.Colon.IsZero())
}

// use returns m with the marks colored as c colors them. The palette may have
// changed since the last call. Callers check colorsPunc first, and pass on a
// nil *puncMarks if it's false: the check is inlined, which matters to small
// values.
func (m *puncMarks) use(c *Palette) *puncMarks {
	if !m.clrs[0].is(&c.Punc) || !m.clrs[1].is(&c.Brackets) || !m.clrs[2].is(&c.Braces) ||
		!m.clrs[3].is(&c.Comma) || !m.clrs[4].is(&c.Colon) {
		m.make(c)
	}
	return m
}

// make makes the marks with the colors of c.
func (m *puncMarks) make(c *Palette) {
	for i, clr := range [...]*Color{&c.Punc, &c.Brackets, &c.Braces, &c.Comma, &c.Colon} {
		t := &m.clrs[i]
		t.prefix = append(t.prefix[:0], clr.Prefix()...)
		t.suffix = append(t.suffix[:0], clr.Suffix()...)
	}
	for _, v := range []byte("[]{},:") {
		clr, mark := puncColor(c, v), &m.marks[puncIndex(v)]
		*mark = append((*mark)[:0], clr.Prefix()...)
		*mark = append(*mark, v)
		*mark = append(*mark, clr.Suffix()...)
	}
}

// puncIndex returns the index in puncMarks.marks of the punctuation mark v,
// which is different for each of the six.
func puncIndex(v byte) byte { return (v>>3 ^ v) & 7 }

// appendPunc appends the punctuation mark v to b, colorized with m, which is
// the encoder's punc. It's kept small enough for the compiler to inline.
func appendPunc(b []byte, m *puncMarks, v byte) []byte {
	if m == nil {
		return append(b, v)
	}
	return append(b, m.marks[puncIndex(v)]...)
}

// puncColor returns the Color to use for punctuation mark v. It selects the
// granular field that governs v: Brackets for [ and ], Braces for { and },
// Comma for , and Colon for : . When the selected granular field is the zero
// value (unset), it falls back to Punc. This preserves backward compatibility
// for callers that set only Punc.
func puncColor(c *Palette, v byte) *Color {
	clr := &c.Punc
	switch v {
	case '[', ']':
		clr = &c.Brackets
	case '{', '}':
		clr = &c.Braces
	case ',':
		clr = &c.Comma
	case ':':
		clr = &c.Colon
	}

	if clr.IsZero() {
		return &c.Punc
	}
	return clr
}

// textMarshalerColor returns the Color to use for values encoded through
// MarshalText or AppendText. When TextMarshaler is the zero value (unset), it
// falls back to String. This preserves backward compatibility for callers
// written before TextMarshaler was added to Palette.
func textMarshalerColor(c *Palette) *Color {
	if c.TextMarshaler.IsZero() {
		return &c.String
	}
	return &c.TextMarshaler
}
