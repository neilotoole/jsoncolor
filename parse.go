package jsoncolor

import (
	"bytes"
	"math"
	"reflect"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// All spaces characters defined in the json specification.
const (
	sp = ' '
	ht = '\t'
	nl = '\n'
	cr = '\r'
)

func skipSpaces(b []byte) []byte {
	b, _ = skipSpacesN(b)
	return b
}

func skipSpacesN(b []byte) ([]byte, int) {
	for i := range b {
		switch b[i] {
		case sp, ht, nl, cr:
		default:
			return b[i:], i
		}
	}
	return nil, len(b)
}

// parseInt parses a decimanl representation of an int64 from b.
//
// The function is equivalent to calling strconv.ParseInt(string(b), 10, 64) but
// it prevents Go from making a memory allocation for converting a byte slice to
// a string (escape analysis fails due to the error returned by strconv.ParseInt).
//
// Because it only works with base 10 the function is also significantly faster
// than strconv.ParseInt.
//
// depth is that of the value, within objects and arrays, which a value that
// isn't a number is parsed at for its error (see inputErrorAt).
func parseInt(b []byte, t reflect.Type, depth int) (int64, []byte, error) {
	var value int64
	var count int

	if len(b) == 0 {
		return 0, b, syntaxError(b, "cannot decode integer from an empty input")
	}

	if b[0] == '-' {
		const maxVal = math.MinInt64
		const lim = maxVal / 10

		if len(b) == 1 {
			return 0, b, syntaxError(b, "cannot decode integer from '-'")
		}

		if len(b) > 2 && b[1] == '0' && '0' <= b[2] && b[2] <= '9' {
			// The number is -0, as the grammar has it, and the digit
			// after it is the caller's, as it is for any other value.
			return 0, b[2:], nil
		}

		for _, d := range b[1:] {
			if d < '0' || d > '9' {
				if count == 0 {
					bs, err := inputErrorAt(b, t, depth)
					return 0, bs, err
				}
				break
			}

			if value < lim {
				r, err := overflowError(b, t)
				return 0, r, err
			}

			value *= 10
			x := int64(d - '0')

			if value < (maxVal + x) {
				r, err := overflowError(b, t)
				return 0, r, err
			}

			value -= x
			count++
		}

		count++
	} else {
		const maxVal = math.MaxInt64
		const lim = maxVal / 10

		if len(b) > 1 && b[0] == '0' && '0' <= b[1] && b[1] <= '9' {
			// The number is 0, and the digit after it the caller's.
			return 0, b[1:], nil
		}

		for _, d := range b {
			if d < '0' || d > '9' {
				if count == 0 {
					bs, err := inputErrorAt(b, t, depth)
					return 0, bs, err
				}
				break
			}
			x := int64(d - '0')

			if value > lim {
				r, err := overflowError(b, t)
				return 0, r, err
			}

			if value *= 10; value > (maxVal - x) {
				r, err := overflowError(b, t)
				return 0, r, err
			}

			value += x
			count++
		}
	}

	if count < len(b) {
		switch b[count] {
		case '.', 'e', 'E': // was this actually a float?
			v, r, err := parseNumber(b)
			if err != nil {
				// Not a number at all, such as "1." or "1e": a syntax
				// error, which stops the decoding (see stopsDecoding),
				// as in encoding/json.
				return 0, r, err
			}
			return 0, r, unmarshalTypeError(v, t)
		}
	}

	return value, b[count:], nil
}

// overflowError returns the error for the integer at the start of b, which
// doesn't fit a t, with the input after it, so that the decoding can go
// on (see stopsDecoding); or a syntax error in the number.
func overflowError(b []byte, t reflect.Type) ([]byte, error) {
	v, r, err := parseNumber(b)
	if err != nil {
		return r, err
	}
	return r, unmarshalOverflow(v, t)
}

// parseUint is like parseInt but for unsigned integers, and depth too.
func parseUint(b []byte, t reflect.Type, depth int) (uint64, []byte, error) {
	const maxVal = math.MaxUint64
	const lim = maxVal / 10

	var value uint64
	var count int

	if len(b) == 0 {
		return 0, b, syntaxError(b, "cannot decode integer value from an empty input")
	}

	if len(b) > 1 && b[0] == '0' && '0' <= b[1] && b[1] <= '9' {
		// The number is 0, and the digit after it the caller's.
		return 0, b[1:], nil
	}

	for _, d := range b {
		if d < '0' || d > '9' {
			if count == 0 {
				bs, err := inputErrorAt(b, t, depth)
				return 0, bs, err
			}
			break
		}
		x := uint64(d - '0')

		if value > lim {
			r, err := overflowError(b, t)
			return 0, r, err
		}

		if value *= 10; value > (maxVal - x) {
			r, err := overflowError(b, t)
			return 0, r, err
		}

		value += x
		count++
	}

	if count < len(b) {
		switch b[count] {
		case '.', 'e', 'E': // was this actually a float?
			v, r, err := parseNumber(b)
			if err != nil {
				// Not a number at all, such as "1." or "1e": a syntax
				// error, which stops the decoding (see stopsDecoding),
				// as in encoding/json.
				return 0, r, err
			}
			return 0, r, unmarshalTypeError(v, t)
		}
	}

	return value, b[count:], nil
}

// parseUintHex parses a hexadecimanl representation of a uint64 from b.
//
// The function is equivalent to calling strconv.ParseUint(string(b), 16, 64) but
// it prevents Go from making a memory allocation for converting a byte slice to
// a string (escape analysis fails due to the error returned by strconv.ParseUint).
//
// Because it only works with base 16 the function is also significantly faster
// than strconv.ParseUint.
func parseUintHex(b []byte) (uint64, []byte, error) {
	const maxVal = math.MaxUint64
	const lim = maxVal / 0x10

	var value uint64
	var count int

	if len(b) == 0 {
		return 0, b, syntaxError(b, "cannot decode hexadecimal value from an empty input")
	}

parseLoop:
	for i, d := range b {
		var x uint64

		switch {
		case d >= '0' && d <= '9':
			x = uint64(d - '0')

		case d >= 'A' && d <= 'F':
			x = uint64(d-'A') + 0xA

		case d >= 'a' && d <= 'f':
			x = uint64(d-'a') + 0xA

		default:
			if i == 0 {
				return 0, b, syntaxError(b, "expected hexadecimal digit but found '%c'", d)
			}
			break parseLoop
		}

		if value > lim {
			return 0, b, syntaxError(b, "hexadecimal value out of range")
		}

		if value *= 0x10; value > (maxVal - x) {
			return 0, b, syntaxError(b, "hexadecimal value out of range")
		}

		value += x
		count++
	}

	return value, b[count:], nil
}

func parseNull(b []byte) ([]byte, []byte, error) {
	if hasNullPrefix(b) {
		return b[:4], b[4:], nil
	}
	return parseLiteralError(b, "null")
}

func parseTrue(b []byte) ([]byte, []byte, error) {
	if hasTruePrefix(b) {
		return b[:4], b[4:], nil
	}
	return parseLiteralError(b, "true")
}

func parseFalse(b []byte) ([]byte, []byte, error) {
	if hasFalsePrefix(b) {
		return b[:5], b[5:], nil
	}
	return parseLiteralError(b, "false")
}

// parseLiteralError returns parseNull's, parseTrue's or parseFalse's error
// for b, which doesn't start with lit. Input that ends partway through lit
// is cut short, and anything else is a syntax error, even when it's as
// short as that: a Decoder must report it without waiting for more input.
func parseLiteralError(b []byte, lit string) ([]byte, []byte, error) {
	if len(b) < len(lit) && lit[:len(b)] == string(b) {
		return nil, b[len(b):], unexpectedEOF(b)
	}
	return nil, b, syntaxError(b, "expected '%s' but found invalid token", lit)
}

func parseNumber(b []byte) (v, r []byte, err error) {
	if len(b) == 0 {
		r, err = b, unexpectedEOF(b)
		return v, r, err
	}

	i := 0
	// sign
	if b[i] == '-' {
		i++
	}

	if i == len(b) {
		r, err = b[i:], syntaxError(b, "missing number value after sign")
		return v, r, err
	}

	if b[i] < '0' || b[i] > '9' {
		r, err = b[i:], syntaxError(b, "expected digit but got '%c'", b[i])
		return v, r, err
	}

	// integer part
	if b[i] == '0' {
		i++
		if i == len(b) || (b[i] != '.' && b[i] != 'e' && b[i] != 'E') {
			v, r = b[:i], b[i:]
			return v, r, err
		}
		if '0' <= b[i] && b[i] <= '9' {
			r, err = b[i:], syntaxError(b, "cannot decode number with leading '0' character")
			return v, r, err
		}
	}

	for i < len(b) && '0' <= b[i] && b[i] <= '9' {
		i++
	}

	// decimal part
	if i < len(b) && b[i] == '.' {
		i++
		decimalStart := i

		for i < len(b) {
			if c := b[i]; c < '0' || c > '9' {
				if i == decimalStart {
					r, err = b[i:], syntaxError(b, "expected digit but found '%c'", c)
					return v, r, err
				}
				break
			}
			i++
		}

		if i == decimalStart {
			r, err = b[i:], syntaxError(b, "expected decimal part after '.'")
			return v, r, err
		}
	}

	// exponent part
	if i < len(b) && (b[i] == 'e' || b[i] == 'E') {
		i++

		if i < len(b) {
			if c := b[i]; c == '+' || c == '-' {
				i++
			}
		}

		if i == len(b) {
			r, err = b[i:], syntaxError(b, "missing exponent in number")
			return v, r, err
		}

		exponentStart := i

		for i < len(b) {
			if c := b[i]; c < '0' || c > '9' {
				if i == exponentStart {
					r, err = b[i:], syntaxError(b, "expected digit but found '%c'", c)
					return v, r, err
				}
				break
			}
			i++
		}
	}

	v, r = b[:i], b[i:]
	return v, r, err
}

func parseUnicode(b []byte) (rune, int, error) {
	if len(b) < 4 {
		return 0, 0, syntaxError(b, "unicode code point must have at least 4 characters")
	}

	u, r, err := parseUintHex(b[:4])
	if err != nil {
		return 0, 0, syntaxError(b, "parsing unicode code point: %s", err)
	}

	if len(r) != 0 {
		return 0, 0, syntaxError(b, "invalid unicode code point")
	}

	return rune(u), 4, nil //nolint:gosec // u is at most 0xFFFF (4 hex digits), always a valid rune
}

func parseStringFast(b []byte) ([]byte, []byte, bool, error) {
	if len(b) == 0 {
		return nil, b, false, unexpectedEOF(b)
	}
	if b[0] != '"' {
		return nil, b, false, syntaxError(b, "expected '\"' at the beginning of a string value")
	}
	if len(b) < 2 {
		return nil, b[len(b):], false, unexpectedEOF(b)
	}

	// Without its closing quote, the string is cut short, but the loop below
	// still reports a bad escape or control character in what there is, so
	// that a Decoder needn't wait for more input to report it.
	n := bytes.IndexByte(b[1:], '"') + 2
	if n > 1 && bytes.IndexByte(b[1:n], '\\') < 0 && asciiValidPrint(b[1:n]) {
		return b[:n], b[n:], false, nil
	}
	if n <= 1 && bytes.IndexByte(b[1:], '\\') < 0 && asciiValidPrint(b[1:]) {
		// Cut short, with nothing in it that could be invalid.
		return nil, b[len(b):], false, syntaxError(b, "missing '\"' at the end of a string value")
	}

	for i := 1; i < len(b); i++ {
		switch b[i] {
		case '\\':
			if i++; i < len(b) {
				switch b[i] {
				case '"', '\\', '/', 'n', 'r', 't', 'f', 'b':
				case 'u':
					if h := b[i+1:]; len(h) < 4 && isHexPrefix(h) {
						// Cut short; the closing quote is missing too.
						return nil, b[len(b):], false, syntaxError(b, "missing '\"' at the end of a string value")
					}
					_, n, err := parseUnicode(b[i+1:])
					if err != nil {
						return nil, b, false, err
					}
					i += n
				default:
					return nil, b, false, syntaxError(b, "invalid character '%c' in string escape code", b[i])
				}
			}

		case '"':
			return b[:i+1], b[i+1:], true, nil

		default:
			if b[i] < 0x20 {
				return nil, b, false, syntaxError(b, "invalid character '%c' in string escape code", b[i])
			}
		}
	}

	return nil, b[len(b):], false, syntaxError(b, "missing '\"' at the end of a string value")
}

func parseString(b []byte) ([]byte, []byte, error) {
	s, b, _, err := parseStringFast(b)
	return s, b, err
}

func parseStringUnquote(b, r []byte) ([]byte, []byte, bool, error) {
	s, b, escaped, err := parseStringFast(b)
	if err != nil {
		return s, b, false, err
	}

	s = s[1 : len(s)-1] // trim the quotes

	if !escaped {
		return s, b, false, nil
	}

	if r == nil {
		r = make([]byte, 0, len(s))
	}

	for len(s) != 0 {
		i := bytes.IndexByte(s, '\\')

		if i < 0 {
			r = appendCoerceInvalidUTF8(r, s)
			break
		}

		r = appendCoerceInvalidUTF8(r, s[:i])
		s = s[i+1:]

		c := s[0]
		switch c {
		case '"', '\\', '/':
			// simple escaped character
		case 'n':
			c = '\n'

		case 'r':
			c = '\r'

		case 't':
			c = '\t'

		case 'b':
			c = '\b'

		case 'f':
			c = '\f'

		case 'u':
			s = s[1:]

			r1, n1, err := parseUnicode(s)
			if err != nil {
				return r, b, true, err
			}
			s = s[n1:]

			if utf16.IsSurrogate(r1) {
				if !hasPrefix(s, `\u`) {
					r1 = unicode.ReplacementChar
				} else {
					r2, n2, err := parseUnicode(s[2:])
					if err != nil {
						return r, b, true, err
					}
					if r1 = utf16.DecodeRune(r1, r2); r1 != unicode.ReplacementChar {
						s = s[2+n2:]
					}
				}
			}

			r = appendRune(r, r1)
			continue

		default: // not sure what this escape sequence is
			return r, b, false, syntaxError(s, "invalid character '%c' in string escape code", c)
		}

		r = append(r, c)
		s = s[1:]
	}

	return r, b, true, nil
}

func appendRune(b []byte, r rune) []byte {
	n := len(b)
	b = append(b, 0, 0, 0, 0)
	return b[:n+utf8.EncodeRune(b[n:], r)]
}

func appendCoerceInvalidUTF8(b, s []byte) []byte {
	c := [4]byte{}

	for _, r := range string(s) {
		b = append(b, c[:utf8.EncodeRune(c[:], r)]...)
	}

	return b
}

// parseObject parses the JSON object at the start of b, whose members are
// depth objects and arrays deep (see parseValueAt).
func parseObject(b []byte, depth int) ([]byte, []byte, error) {
	if len(b) < 2 {
		return nil, b[len(b):], unexpectedEOF(b)
	}

	if b[0] != '{' {
		return nil, b, syntaxError(b, "expected '{' at the beginning of an object value")
	}

	var err error
	a := b
	n := len(b)
	i := 0

	b = b[1:]
	for {
		b = skipSpaces(b)

		if len(b) == 0 {
			return nil, b, syntaxError(b, "cannot decode object from empty input")
		}

		if b[0] == '}' {
			j := (n - len(b)) + 1
			return a[:j], a[j:], nil
		}

		if i != 0 {
			if len(b) == 0 {
				return nil, b, syntaxError(b, "unexpected EOF after object field value")
			}
			if b[0] != ',' {
				return nil, b, syntaxError(b, "expected ',' after object field value but found '%c'", b[0])
			}
			b = skipSpaces(b[1:])
			if len(b) == 0 {
				return nil, b, unexpectedEOF(b)
			}
			if b[0] == '}' {
				return nil, b, syntaxError(b, "unexpected trailing comma after object field")
			}
		}

		_, b, err = parseString(b)
		if err != nil {
			return nil, b, err
		}
		b = skipSpaces(b)

		if len(b) == 0 {
			return nil, b, syntaxError(b, "unexpected EOF after object field key")
		}
		if b[0] != ':' {
			return nil, b, syntaxError(b, "expected ':' after object field key but found '%c'", b[0])
		}
		b = skipSpaces(b[1:])

		_, b, err = parseValueAt(b, depth)
		if err != nil {
			return nil, b, err
		}

		i++
	}
}

// parseArray parses the JSON array at the start of b, whose elements are
// depth objects and arrays deep (see parseValueAt).
func parseArray(b []byte, depth int) ([]byte, []byte, error) {
	if len(b) < 2 {
		return nil, b[len(b):], unexpectedEOF(b)
	}

	if b[0] != '[' {
		return nil, b, syntaxError(b, "expected '[' at the beginning of array value")
	}

	var err error
	a := b
	n := len(b)
	i := 0

	b = b[1:]
	for {
		b = skipSpaces(b)

		if len(b) == 0 {
			return nil, b, syntaxError(b, "missing closing ']' after array value")
		}

		if b[0] == ']' {
			j := (n - len(b)) + 1
			return a[:j], a[j:], nil
		}

		if i != 0 {
			if len(b) == 0 {
				return nil, b, syntaxError(b, "unexpected EOF after array element")
			}
			if b[0] != ',' {
				return nil, b, syntaxError(b, "expected ',' after array element but found '%c'", b[0])
			}
			b = skipSpaces(b[1:])
			if len(b) == 0 {
				return nil, b, unexpectedEOF(b)
			}
			if b[0] == ']' {
				return nil, b, syntaxError(b, "unexpected trailing comma after object field")
			}
		}

		_, b, err = parseValueAt(b, depth)
		if err != nil {
			return nil, b, err
		}

		i++
	}
}

// parseValue parses the JSON value at the start of b, a value at the top
// level: see parseValueAt.
func parseValue(b []byte) ([]byte, []byte, error) {
	return parseValueAt(b, 0)
}

// parseValueAt parses the JSON value at the start of b, returning it and
// the rest of b. The value is within depth objects and arrays: one that
// opens more than maxDepth fails with a *decodeDepthError, as encoding/json
// fails, and so the recursion here is bounded.
func parseValueAt(b []byte, depth int) ([]byte, []byte, error) {
	if len(b) != 0 {
		switch b[0] {
		case '{':
			if depth >= maxDepth {
				return nil, b, &decodeDepthError{rest: b[1:]}
			}
			return parseObject(b, depth+1)
		case '[':
			if depth >= maxDepth {
				return nil, b, &decodeDepthError{rest: b[1:]}
			}
			return parseArray(b, depth+1)
		case '"':
			return parseString(b)
		case 'n':
			return parseNull(b)
		case 't':
			return parseTrue(b)
		case 'f':
			return parseFalse(b)
		case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
			return parseNumber(b)
		default:
			return nil, b, syntaxError(b, "invalid character '%c' looking for beginning of value", b[0])
		}
	}
	return nil, b, syntaxError(b, "unexpected end of JSON input")
}

func hasNullPrefix(b []byte) bool {
	return len(b) >= 4 && string(b[:4]) == "null"
}

func hasTruePrefix(b []byte) bool {
	return len(b) >= 4 && string(b[:4]) == "true"
}

func hasFalsePrefix(b []byte) bool {
	return len(b) >= 5 && string(b[:5]) == "false"
}

func hasPrefix(b []byte, s string) bool {
	return len(b) >= len(s) && s == string(b[:len(s)])
}
