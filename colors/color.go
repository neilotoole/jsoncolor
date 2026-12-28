package colors

import (
	"slices"
	"strconv"
	"strings"
)

// Reset is the ANSI escape sequence that turns off all styling, SGR 0. It is
// the ending that [Default]'s colors have.
const Reset = "\x1b[0m"

// Color is the color of a token: a prefix that is written before it, such as
// "\x1b[36m", and a suffix that is written after it, to end the color. The
// zero value is no color: the token is written as it is.
//
// Make a Color with [SGR], which works out the suffix, or with [Raw], which
// is given both:
//
//	palette := colors.Default()
//	palette.Number = colors.SGR(36)                   // cyan
//	palette.Key = colors.Raw("\x1b[1m", colors.Reset) // bold
//
// The suffix matters when JSON is written inside text that is already
// styled, such as a line with a background color. [Reset] turns off that
// style too, from the first colored token on. The suffix of a Color from SGR
// turns off only the kinds of style that the Color sets, so the others stay
// on. No suffix can bring back a style that the prefix replaced, unless it
// is known what that was: to write a green string inside red text, use
// Raw("\x1b[32m", "\x1b[31m").
type Color struct {
	prefix, suffix string
}

// Raw returns the Color that writes prefix before a token and suffix after
// it, both as given. If suffix is empty, nothing is written after the token,
// and the color stays on. If prefix is empty, the result is the zero Color,
// and suffix is ignored.
func Raw(prefix, suffix string) Color {
	if prefix == "" {
		return Color{}
	}
	return Color{prefix: prefix, suffix: suffix}
}

// SGR returns the Color with the given ANSI SGR ("Select Graphic Rendition")
// codes, such as 1 for bold, 36 for cyan, or 38, 5, 208 for color 208 of the
// 256-color palette. With no codes, it returns the zero Color.
//
// The Color's suffix turns off what the codes turn on, and no more: for
// SGR(1, 36), it is "\x1b[22;39m". Bold (1) and faint (2) can only be turned
// off together. The codes that SGR can turn off are 1 to 9, 30 to 37, 40 to
// 47, 90 to 97, 100 to 107, and 38 and 48 with the codes that specify their
// color. If there is any other code, the suffix is [Reset].
//
// A terminal that doesn't support 38;5;n or 38;2;r;g;b may read the numbers
// as other styles, which the suffix then leaves on. For those terminals, use
// [Raw] with [Reset].
func SGR(codes ...int) Color {
	if len(codes) == 0 {
		return Color{}
	}
	return Color{prefix: sequence(codes), suffix: sgrSuffix(codes)}
}

// Prefix returns what is written before a token.
func (c Color) Prefix() string { return c.prefix }

// Suffix returns what is written after a token.
func (c Color) Suffix() string { return c.suffix }

// IsZero reports whether c is the zero Color, which is no color.
func (c Color) IsZero() bool { return c.prefix == "" }

// sequence returns the escape sequence for the SGR codes.
func sequence(codes []int) string {
	var sb strings.Builder
	sb.WriteString("\x1b[")
	for i, code := range codes {
		if i != 0 {
			sb.WriteByte(';')
		}
		sb.WriteString(strconv.Itoa(code))
	}
	sb.WriteByte('m')
	return sb.String()
}

// sgrSuffix returns the escape sequence that turns off what codes turn on,
// or Reset if they have one that it doesn't know how to turn off.
func sgrSuffix(codes []int) string {
	var off []int
	for len(codes) != 0 {
		code, n := sgrOff(codes)
		if n == 0 {
			return Reset
		}
		if !slices.Contains(off, code) {
			off = append(off, code)
		}
		codes = codes[n:]
	}
	return sequence(off)
}

// sgrOff returns the code that turns off the style that codes starts with,
// and how many of codes make up that style, or 0 if it isn't known.
func sgrOff(codes []int) (off, n int) {
	switch c := codes[0]; {
	case c == 1, c == 2:
		return 22, 1
	case c == 5, c == 6:
		return 25, 1
	case c >= 3 && c <= 9:
		return c + 20, 1
	case c >= 30 && c <= 37, c >= 90 && c <= 97:
		return 39, 1
	case c >= 40 && c <= 47, c >= 100 && c <= 107:
		return 49, 1
	case c == 38, c == 48:
		// 38;5;n and 38;2;r;g;b are each one style.
		switch {
		case len(codes) >= 3 && codes[1] == 5:
			return c + 1, 3
		case len(codes) >= 5 && codes[1] == 2:
			return c + 1, 5
		}
	}
	return 0, 0
}
