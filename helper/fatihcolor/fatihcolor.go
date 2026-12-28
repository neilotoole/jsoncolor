// Package fatihcolor provides an adapter between fatih/color
// and neilotoole/jsoncolor's native mechanism. See ToCoreColors.
package fatihcolor

import (
	"strconv"
	"strings"

	"github.com/fatih/color"

	"github.com/neilotoole/jsoncolor"
	"github.com/neilotoole/jsoncolor/colors"
)

// Colors encapsulates JSON color output, using fatih/color elements.
// It can be converted to a jsoncolor.Palette using ToCoreColors.
type Colors struct {
	// Bool is the color for boolean values.
	Bool *color.Color

	// Bytes is the color for byte / binary values.
	Bytes *color.Color

	// Datetime is the color for time-related values.
	Datetime *color.Color

	// Null is the color for null.
	Null *color.Color

	// Number is the color for number values, including int,
	// float, decimal etc.
	Number *color.Color

	// String is the color for string values.
	String *color.Color

	// Key is the color for keys such as a JSON field name.
	Key *color.Color

	// Punc is the color for punctuation such as colons, braces, etc.
	// Frequently Punc will just be color.Bold.
	Punc *color.Color

	// TextMarshaler is the color for types implementing encoding.TextMarshaler.
	TextMarshaler *color.Color
}

// DefaultColors returns default Colors instance.
func DefaultColors() *Colors {
	return &Colors{
		Bool:          color.New(color.FgYellow),
		Bytes:         color.New(color.Faint),
		Datetime:      color.New(color.FgGreen, color.Faint),
		Key:           color.New(color.FgBlue, color.Bold),
		Null:          color.New(color.Faint),
		Number:        color.New(color.FgCyan),
		String:        color.New(color.FgGreen),
		Punc:          color.New(color.Bold),
		TextMarshaler: color.New(color.FgGreen),
	}
}

// ToCoreColors converts clrs to a core jsoncolor.Palette instance.
func ToCoreColors(clrs *Colors) *jsoncolor.Palette {
	if clrs == nil {
		return nil
	}

	return &jsoncolor.Palette{
		Null:          ToCoreColor(clrs.Null),
		Bool:          ToCoreColor(clrs.Bool),
		Number:        ToCoreColor(clrs.Number),
		String:        ToCoreColor(clrs.String),
		Key:           ToCoreColor(clrs.Key),
		Bytes:         ToCoreColor(clrs.Bytes),
		Time:          ToCoreColor(clrs.Datetime),
		Punc:          ToCoreColor(clrs.Punc),
		TextMarshaler: ToCoreColor(clrs.TextMarshaler),
	}
}

// ToCoreColor returns the jsoncolor.Color that styles a token as c does. Its
// suffix turns off only the kinds of style that c sets, so it can differ from
// what c itself writes. If c has a code that [colors.SGR] can't turn off, the
// suffix is [colors.Reset].
func ToCoreColor(c *color.Color) jsoncolor.Color {
	if c == nil {
		return jsoncolor.Color{}
	}

	// fatih/color doesn't export a Color's codes, so get them from the
	// escape sequence that it prints before a space. Make a copy, because
	// the package-level color.NoColor could be true.
	c2 := *c
	c2.EnableColor()

	prefix, _, _ := strings.Cut(c2.Sprint(" "), " ")
	codes, ok := sgrCodes(prefix)
	if !ok {
		return colors.Raw(prefix, colors.Reset)
	}
	return colors.SGR(codes...)
}

// sgrCodes returns the codes in seq, if it is one SGR escape sequence that
// has some.
func sgrCodes(seq string) (codes []int, ok bool) {
	seq, ok1 := strings.CutPrefix(seq, "\x1b[")
	seq, ok2 := strings.CutSuffix(seq, "m")
	if !ok1 || !ok2 {
		return nil, false
	}
	for s := range strings.SplitSeq(seq, ";") {
		code, err := strconv.Atoi(s)
		if err != nil {
			return nil, false
		}
		codes = append(codes, code)
	}
	return codes, true
}
