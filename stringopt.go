// Portions of this file are adapted from Go's
// encoding/json/internal/jsonwire (decode.go):
//
// Copyright 2023 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE-GO file.

package jsoncolor

import (
	"reflect"
	"strconv"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

// The JSON literals, and an *UnmarshalTypeError's Value for a JSON string,
// as encoding/json names it.
const (
	literalNull  = "null"
	literalTrue  = "true"
	literalFalse = "false"
	valueString  = "string"
)

// constructStringOptionDecodeFunc returns the decoder of a struct field
// with the string option whose type is t, or a pointer to t if ptr, where
// t is a bool, an integer, a float or a string type without unmarshaling
// methods. It decodes as Go 1.27's encoding/json does, with json/v2's
// legacy semantics for the option (#90):
//
//   - null leaves the value as it is; for a pointer, it sets it to nil.
//   - A JSON string is decoded by decodeStringOption.
//   - Any other JSON value is an *UnmarshalTypeError naming its kind.
//   - For a pointer, a JSON string that is exactly "null" sets it to nil,
//     rather than what it points to; the pointer is allocated first.
func constructStringOptionDecodeFunc(t reflect.Type, ptr bool) decodeFunc {
	decode := func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return d.decodeStringOption(b, p, t)
	}
	if !ptr {
		return decode
	}
	return constructStringOptionPointerDecodeFunc(t, decode)
}

// constructStringOptionPointerDecodeFunc returns the decoder of a pointer
// to t for a struct field with the string option, given decode, which
// decodes a t for that field. As in encoding/json, null sets the pointer
// to nil; anything else is decoded into what it points to, which is
// allocated first, and then a JSON string that is exactly "null" sets it
// to nil.
func constructStringOptionPointerDecodeFunc(t reflect.Type, decode decodeFunc) decodeFunc {
	return func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		r, err := d.decodePointer(b, p, t, decode)
		if err == nil && hasPrefix(b, `"null"`) {
			*(*unsafe.Pointer)(p) = nil
		}
		return r, err
	}
}

// decodeStringOption decodes b, a JSON value, into the value of type t at
// p, for a field with the string option. It also decodes a map key of an
// integer or float type t from its name (see constructMapKeyDecodeFunc),
// which encoding/json reads as it reads such a field. A JSON string holds
// the value as Go 1.27's encoding/json reads it:
//
//   - An integer or a float is parsed by strconv in Go's syntax, so "+1"
//     and "012" are accepted, and so are "NaN" and "Inf" for a float. If
//     that fails, "null" leaves the value as it is, and anything else is
//     an *UnmarshalTypeError whose Value is "number" and the string.
//   - A bool is "true" or "false", and "null" leaves it as it is. Anything
//     else is an *UnmarshalTypeError whose Value is "string" and the JSON
//     string, wrapping strconv.ErrSyntax.
//   - A string is "null", which leaves it as it is, or exactly one JSON
//     string. Anything else is an *UnmarshalTypeError whose Value is
//     "string", wrapping the *SyntaxError for the inner value.
func (d decoder) decodeStringOption(b []byte, p unsafe.Pointer, t reflect.Type) ([]byte, error) {
	if len(b) == 0 || b[0] != '"' {
		v, r, err := d.parseValue(b)
		switch {
		case err != nil:
			return r, err
		case v[0] == 'n':
			return r, nil
		}
		return r, &UnmarshalTypeError{Value: jsonKindName(v[0]), Type: t}
	}

	s, r, isNew, err := parseStringUnquote(b, nil)
	if err != nil {
		return r, err
	}
	// str is only read, and not kept, so it needn't be copied.
	str := *(*string)(unsafe.Pointer(&s))

	switch k := t.Kind(); k { //nolint:exhaustive // the kinds stringify passes
	case reflect.Bool:
		switch str {
		case literalTrue:
			*(*bool)(p) = true
		case literalFalse:
			*(*bool)(p) = false
		case literalNull:
		default:
			e := &UnmarshalTypeError{Value: valueString + " " + string(b[:len(b)-len(r)]), Type: t}
			return r, unmarshalTypeErrorWithErr(e, strconv.ErrSyntax)
		}

	case reflect.String:
		if str == literalNull {
			return r, nil
		}
		u, serr := unquoteStrict(s)
		if serr != nil {
			// As jsontext.AppendUnquote reports it, at offset 0.
			e := &UnmarshalTypeError{Value: valueString, Type: t}
			return r, unmarshalTypeErrorWithErr(e, newSyntaxError(serr.message(), 0))
		}
		// u is new, or part of s. s starts with '"', so the JSON string it
		// is the content of has escapes, and parseStringUnquote made s
		// new: either way u needn't be copied.
		if isNew {
			*(*string)(p) = *(*string)(unsafe.Pointer(&u))
		} else {
			*(*string)(p) = string(u)
		}

	case reflect.Float32, reflect.Float64:
		f, ferr := strconv.ParseFloat(str, t.Bits())
		if ferr != nil {
			return r, stringOptionNumberError(s, t)
		}
		if k == reflect.Float32 {
			*(*float32)(p) = float32(f)
		} else {
			*(*float64)(p) = f
		}

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		bits := t.Bits()
		var n int64
		m, neg, ok := parseDecimal(str)
		// m is in t's range if it is below 1<<(bits-1), or equal to it and
		// negative.
		if lim := uint64(1) << (bits - 1); ok && (m < lim || neg && m == lim) {
			n = int64(m) //nolint:gosec // m <= 1<<63; 1<<63 becomes, and stays when negated, math.MinInt64
			if neg {
				n = -n
			}
		} else if n, err = strconv.ParseInt(str, 10, bits); err != nil {
			return r, stringOptionNumberError(s, t)
		}
		//nolint:exhaustive,gosec // the signed integers; n is in t's range
		switch k {
		case reflect.Int:
			*(*int)(p) = int(n)
		case reflect.Int8:
			*(*int8)(p) = int8(n)
		case reflect.Int16:
			*(*int16)(p) = int16(n)
		case reflect.Int32:
			*(*int32)(p) = int32(n)
		default:
			*(*int64)(p) = n
		}

	default: // the unsigned integers
		n, neg, ok := parseDecimal(str)
		if bits := t.Bits(); !ok || neg || bits < 64 && n >= 1<<bits {
			if n, err = strconv.ParseUint(str, 10, bits); err != nil {
				return r, stringOptionNumberError(s, t)
			}
		}
		//nolint:exhaustive,gosec // the unsigned integers; n is in t's range
		switch k {
		case reflect.Uint:
			*(*uint)(p) = uint(n)
		case reflect.Uint8:
			*(*uint8)(p) = uint8(n)
		case reflect.Uint16:
			*(*uint16)(p) = uint16(n)
		case reflect.Uint32:
			*(*uint32)(p) = uint32(n)
		case reflect.Uintptr:
			*(*uintptr)(p) = uintptr(n)
		default:
			*(*uint64)(p) = n
		}
	}
	return r, nil
}

// parseDecimal returns the magnitude of s, whether s is negative, and
// true, if s is an optional '-' and then 1 to 19 decimal digits, which
// always fit in a uint64. For anything else it returns false, and s is
// left to strconv, which is slower.
func parseDecimal(s string) (n uint64, neg, ok bool) {
	if len(s) != 0 && s[0] == '-' {
		neg, s = true, s[1:]
	}
	if len(s) == 0 || len(s) > 19 {
		return 0, false, false
	}
	for i := 0; i < len(s); i++ {
		c := s[i] - '0'
		if c > 9 {
			return 0, false, false
		}
		n = n*10 + uint64(c)
	}
	return n, neg, true
}

// stringOptionNumberError returns nil if s, the content of a JSON string
// that is not a number of type t, is "null", which leaves the value as it
// is, and otherwise the *UnmarshalTypeError encoding/json reports for it.
func stringOptionNumberError(s []byte, t reflect.Type) error {
	if string(s) == literalNull {
		return nil
	}
	return &UnmarshalTypeError{Value: "number " + string(s), Type: t}
}

// jsonKindName is the name encoding/json gives, in an
// *UnmarshalTypeError's Value, to the kind of the JSON value starting with
// c, which is not a string or null.
func jsonKindName(c byte) string {
	switch c {
	case 't', 'f':
		return "bool"
	case '{':
		return valueObject
	case '[':
		return "array"
	default:
		return "number"
	}
}

// unquoteStrict returns the content of src, which must be exactly one JSON
// string with nothing around it, unescaped, or the error
// jsonwire.AppendUnquote reports for it. Unlike parseStringUnquote, it
// rejects an escaped surrogate half that isn't part of a pair. src is the
// content of a JSON string; if it starts with '"', that string has
// escapes, so parseStringUnquote has replaced any invalid UTF-8 in src.
//
// It follows jsonwire.AppendUnquote closely, in one function, so that the
// two can be compared.
//
//nolint:gocognit // see above
func unquoteStrict(src []byte) ([]byte, *scanError) {
	if len(src) == 0 {
		return nil, scanEOF(0)
	}
	if src[0] != '"' {
		return nil, invalidCharAt(src, 0, `at start of string (expecting '"')`)
	}

	var dst []byte // nil until an escape: then src[1:n] is the content
	i, n := 1, 1
	var serr *scanError
	for n < len(src) {
		for n < len(src) && src[n] < utf8.RuneSelf && src[n] >= ' ' && src[n] != '\\' && src[n] != '"' {
			n++
		}
		if n >= len(src) {
			break
		}
		if src[n] == '"' {
			if dst == nil {
				dst = src[1:n]
			} else {
				dst = append(dst, src[i:n]...)
			}
			n++
			if n < len(src) {
				serr = invalidCharAt(src, n, "after string value")
			}
			return dst, serr
		}

		switch r, rn := utf8.DecodeRune(src[n:]); {
		case rn > 1:
			n += rn
		case r == '\\':
			if dst == nil {
				dst = make([]byte, 0, len(src))
			}
			dst = append(dst, src[i:n]...)
			if len(src) < n+2 {
				return dst, scanEOF(n)
			}
			switch c := src[n+1]; c {
			case '"', '\\', '/':
				dst = append(dst, c)
				n += 2
			case 'b':
				dst = append(dst, '\b')
				n += 2
			case 'f':
				dst = append(dst, '\f')
				n += 2
			case 'n':
				dst = append(dst, '\n')
				n += 2
			case 'r':
				dst = append(dst, '\r')
				n += 2
			case 't':
				dst = append(dst, '\t')
				n += 2
			case 'u':
				if len(src) < n+6 {
					if hasEscapedUTF16Prefix(src[n:], false) {
						return dst, scanEOF(n)
					}
					return dst, invalidEscapeSequence(n, src[n:])
				}
				v1, ok := parseHexUint16(src[n+2 : n+6])
				if !ok {
					return dst, invalidEscapeSequence(n, src[n:n+6])
				}
				n += 6

				ru := rune(v1)
				if utf16.IsSurrogate(ru) {
					ru = utf8.RuneError
					if len(src) < n+6 {
						if hasEscapedUTF16Prefix(src[n:], true) {
							return utf8.AppendRune(dst, ru), scanEOF(n)
						}
						serr = invalidEscapeSequence(n-6, src[n-6:])
					} else if v2, ok := parseHexUint16(src[n+2 : n+6]); src[n] != '\\' || src[n+1] != 'u' || !ok {
						serr = invalidEscapeSequence(n-6, src[n-6:n+6])
					} else if ru = utf16.DecodeRune(rune(v1), rune(v2)); ru == utf8.RuneError {
						serr = invalidEscapeSequence(n-6, src[n-6:n+6])
					} else {
						n += 6
					}
				}
				dst = utf8.AppendRune(dst, ru)
			default:
				return dst, invalidEscapeSequence(n, src[n:n+2])
			}
			i = n
		case r == utf8.RuneError:
			// Unreachable for src as decodeStringOption passes it, but
			// handled as jsonwire does, less the error.
			if dst == nil {
				dst = make([]byte, 0, len(src))
			}
			dst = append(dst, src[i:n]...)
			if !utf8.FullRune(src[n:]) {
				return dst, scanEOF(n)
			}
			dst = append(dst, "\uFFFD"...)
			n += rn
			i = n
		default: // r < ' '
			dst = append(dst, src[i:n]...)
			return dst, invalidCharAt(src, n, "in string (expecting non-control character)")
		}
	}
	return append(dst, src[i:n]...), scanEOF(n)
}

// hasEscapedUTF16Prefix reports whether b is possibly the truncated prefix
// of a \uFFFF escape sequence, and, if lowerSurrogateHalf, of one for the
// lower half of a surrogate pair, \uDC00 to \uDFFF.
func hasEscapedUTF16Prefix(b []byte, lowerSurrogateHalf bool) bool {
	for i := range len(b) {
		switch c := b[i]; {
		case i == 0 && c != '\\':
			return false
		case i == 1 && c != 'u':
			return false
		case i == 2 && lowerSurrogateHalf && c != 'd' && c != 'D':
			return false
		case i == 3 && lowerSurrogateHalf && (c < 'c' || c > 'f') && (c < 'C' || c > 'F'):
			return false
		case i >= 2 && i < 6 && !isHexDigit(c):
			return false
		}
	}
	return true
}

// parseHexUint16 parses b, four hex digits, as a uint16.
func parseHexUint16(b []byte) (uint16, bool) {
	if len(b) != 4 {
		return 0, false
	}
	var v uint16
	for _, c := range b {
		switch {
		case '0' <= c && c <= '9':
			c -= '0'
		case 'a' <= c && c <= 'f':
			c = c - 'a' + 10
		case 'A' <= c && c <= 'F':
			c = c - 'A' + 10
		default:
			return 0, false
		}
		v = v<<4 | uint16(c)
	}
	return v, true
}

// invalidEscapeSequence reports what, at pos, as jsonwire does: as an
// invalid surrogate pair if it is longer than one escape sequence.
func invalidEscapeSequence(pos int, what []byte) *scanError {
	e := invalidEscape(pos, what)
	if len(what) > 6 {
		e.label = "surrogate pair"
	}
	return e
}
