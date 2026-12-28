// Package colors has the palette types for colored JSON output: which color
// each kind of token gets. They are shared by the packages of the
// [jsoncolor] module that write JSON, so a palette made for one works in
// the others. [IsColorTerminal] reports whether a writer can show color.
//
// [jsoncolor]: https://pkg.go.dev/github.com/neilotoole/jsoncolor
package colors

import stdjson2 "encoding/json/v2"

// options is unexported so that Palette's embedded Options isn't an
// exported field.
type options = stdjson2.Options

// Palette has the color for each kind of token in JSON output. A nil or zero
// Palette gives plain output.
//
// An encoder only reads the palette it is given, so one can be shared by
// several, also at the same time, as long as nothing changes it meanwhile.
//
// A *Palette is an encoding/json/v2 option, so that jsoncolor/v2 can take
// it with the other options of a call. encoding/json/v2 itself doesn't
// know it: jsoncolor/v2 takes it out before calling encoding/json/v2.
type Palette struct {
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

	// options makes *Palette satisfy encoding/json/v2's sealed Options.
	// It is always nil. The tag stops encoding/json/v2 from rejecting the
	// Palette type over this field when asked to marshal or unmarshal one.
	options `json:"-"`
}

// Default returns a new palette, the default one.
// These colors largely follow jq's default colorization,
// with some deviation.
func Default() *Palette {
	return &Palette{
		Null:   Raw("\x1b[2m", Reset),
		Bool:   Raw("\x1b[1m", Reset),
		Number: Raw("\x1b[36m", Reset),
		String: Raw("\x1b[32m", Reset),
		Key:    Raw("\x1b[34;1m", Reset),
		Bytes:  Raw("\x1b[2m", Reset),
		Time:   Raw("\x1b[32;2m", Reset),
		Punc:   Color{}, // No colorization
		// The granular punctuation fields (Brackets, Braces, Comma,
		// Colon) are intentionally left as the zero value so that they
		// fall back to Punc, preserving the default (uncolored)
		// punctuation behavior.
		TextMarshaler: Raw("\x1b[32m", Reset), // Same as String
	}
}
