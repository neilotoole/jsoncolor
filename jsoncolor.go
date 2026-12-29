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
// jsoncolor tracks Go 1.27's encoding/json. It does not yet implement an API
// compatible with encoding/json/v2; that will come in a later release. It
// needs the encoding/json/v2 package, so it doesn't build with
// GOEXPERIMENT=nojsonv2. Compact, HTMLEscape and Indent call encoding/json's.
//
// jsoncolor is layered onto a fork of github.com/segmentio/encoding/json; see
// SEGMENTIO_README.md for the upstream package's documentation.
package jsoncolor

import (
	"unsafe"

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
	clrs  puncColors // What marks was made from.
	set   bool       // Whether clrs colors any mark.
	marks [8][]byte  // By puncIndex.
}

// puncColors is the part of a Palette that colors punctuation: Punc,
// Brackets, Braces, Comma and Colon, which are next to each other in it.
type puncColors [5]Color

// These fail to compile if the fields of puncColors move in Palette.
const (
	_ = -(unsafe.Offsetof(Palette{}.Brackets) - unsafe.Offsetof(Palette{}.Punc) - 1*unsafe.Sizeof(Color{}))
	_ = -(unsafe.Offsetof(Palette{}.Braces) - unsafe.Offsetof(Palette{}.Punc) - 2*unsafe.Sizeof(Color{}))
	_ = -(unsafe.Offsetof(Palette{}.Comma) - unsafe.Offsetof(Palette{}.Punc) - 3*unsafe.Sizeof(Color{}))
	_ = -(unsafe.Offsetof(Palette{}.Colon) - unsafe.Offsetof(Palette{}.Punc) - 4*unsafe.Sizeof(Color{}))
)

// words is the memory of a puncColors: the pointers and lengths of its
// strings. If two have the same words, they have the same colors. The
// converse isn't so, but then the marks are only made again.
type words [unsafe.Sizeof(puncColors{}) / unsafe.Sizeof(uintptr(0))]uintptr

// use returns m with the marks colored as c colors them, or nil if c is nil
// or doesn't color any. The palette may have changed since the last call.
func (m *puncMarks) use(c *Palette) *puncMarks {
	if c == nil {
		return nil
	}
	if *(*words)(unsafe.Pointer(&c.Punc)) != *(*words)(unsafe.Pointer(&m.clrs)) {
		m.make(c)
	}
	if !m.set {
		return nil
	}
	return m
}

// make makes the marks with the colors of c.
func (m *puncMarks) make(c *Palette) {
	m.clrs = puncColors{c.Punc, c.Brackets, c.Braces, c.Comma, c.Colon}
	m.set = m.clrs != puncColors{}
	if !m.set {
		return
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
