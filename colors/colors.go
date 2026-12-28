// Package colors has the palette types for colored JSON output: which color
// each kind of token gets. They are shared by the packages of the
// [jsoncolor] module that write JSON, so a palette made for one works in
// the others.
//
// [jsoncolor]: https://pkg.go.dev/github.com/neilotoole/jsoncolor
package colors

// Colors is a palette: the color for each kind of token in JSON output. A nil
// or zero Colors gives plain output.
//
// Each field supplies only the prefix for its token class; the encoder always
// closes a colorized token with the fixed ANSI reset "\x1b[0m". See [Color]
// for what that means when jsoncolor output is nested inside styled output.
//
// An encoder only reads the palette it is given, so one can be shared by
// several, also at the same time, as long as nothing changes it meanwhile.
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

// Default returns a new palette, the default one.
// These colors largely follow jq's default colorization,
// with some deviation.
func Default() *Colors {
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
