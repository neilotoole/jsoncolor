package jsoncolor

import (
	"bytes"
	"encoding"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"time"
	"unsafe"
)

func (d decoder) decodeNull(b []byte, _ unsafe.Pointer) ([]byte, error) {
	if hasNullPrefix(b) {
		return b[4:], nil
	}
	return inputError(b, nullType)
}

func (d decoder) decodeBool(b []byte, p unsafe.Pointer) ([]byte, error) {
	switch {
	case hasTruePrefix(b):
		*(*bool)(p) = true
		return b[4:], nil

	case hasFalsePrefix(b):
		*(*bool)(p) = false
		return b[5:], nil

	case hasNullPrefix(b):
		return b[4:], nil

	default:
		return inputError(b, boolType)
	}
}

func (d decoder) decodeInt(b []byte, p unsafe.Pointer) ([]byte, error) {
	if hasNullPrefix(b) {
		return b[4:], nil
	}

	v, r, err := parseInt(b, intType)
	if err != nil {
		return r, err
	}

	*(*int)(p) = int(v)
	return r, nil
}

func (d decoder) decodeInt8(b []byte, p unsafe.Pointer) ([]byte, error) {
	if hasNullPrefix(b) {
		return b[4:], nil
	}

	v, r, err := parseInt(b, int8Type)
	if err != nil {
		return r, err
	}

	if v < math.MinInt8 || v > math.MaxInt8 {
		return r, unmarshalOverflow(b[:len(b)-len(r)], int8Type)
	}

	*(*int8)(p) = int8(v)
	return r, nil
}

func (d decoder) decodeInt16(b []byte, p unsafe.Pointer) ([]byte, error) {
	if hasNullPrefix(b) {
		return b[4:], nil
	}

	v, r, err := parseInt(b, int16Type)
	if err != nil {
		return r, err
	}

	if v < math.MinInt16 || v > math.MaxInt16 {
		return r, unmarshalOverflow(b[:len(b)-len(r)], int16Type)
	}

	*(*int16)(p) = int16(v)
	return r, nil
}

func (d decoder) decodeInt32(b []byte, p unsafe.Pointer) ([]byte, error) {
	if hasNullPrefix(b) {
		return b[4:], nil
	}

	v, r, err := parseInt(b, int32Type)
	if err != nil {
		return r, err
	}

	if v < math.MinInt32 || v > math.MaxInt32 {
		return r, unmarshalOverflow(b[:len(b)-len(r)], int32Type)
	}

	*(*int32)(p) = int32(v)
	return r, nil
}

func (d decoder) decodeInt64(b []byte, p unsafe.Pointer) ([]byte, error) {
	if hasNullPrefix(b) {
		return b[4:], nil
	}

	v, r, err := parseInt(b, int64Type)
	if err != nil {
		return r, err
	}

	*(*int64)(p) = v
	return r, nil
}

func (d decoder) decodeUint(b []byte, p unsafe.Pointer) ([]byte, error) {
	if hasNullPrefix(b) {
		return b[4:], nil
	}

	v, r, err := parseUint(b, uintType)
	if err != nil {
		return r, err
	}

	*(*uint)(p) = uint(v)
	return r, nil
}

func (d decoder) decodeUintptr(b []byte, p unsafe.Pointer) ([]byte, error) {
	if hasNullPrefix(b) {
		return b[4:], nil
	}

	v, r, err := parseUint(b, uintptrType)
	if err != nil {
		return r, err
	}

	*(*uintptr)(p) = uintptr(v)
	return r, nil
}

func (d decoder) decodeUint8(b []byte, p unsafe.Pointer) ([]byte, error) {
	if hasNullPrefix(b) {
		return b[4:], nil
	}

	v, r, err := parseUint(b, uint8Type)
	if err != nil {
		return r, err
	}

	if v > math.MaxUint8 {
		return r, unmarshalOverflow(b[:len(b)-len(r)], uint8Type)
	}

	*(*uint8)(p) = uint8(v)
	return r, nil
}

func (d decoder) decodeUint16(b []byte, p unsafe.Pointer) ([]byte, error) {
	if hasNullPrefix(b) {
		return b[4:], nil
	}

	v, r, err := parseUint(b, uint16Type)
	if err != nil {
		return r, err
	}

	if v > math.MaxUint16 {
		return r, unmarshalOverflow(b[:len(b)-len(r)], uint16Type)
	}

	*(*uint16)(p) = uint16(v)
	return r, nil
}

func (d decoder) decodeUint32(b []byte, p unsafe.Pointer) ([]byte, error) {
	if hasNullPrefix(b) {
		return b[4:], nil
	}

	v, r, err := parseUint(b, uint32Type)
	if err != nil {
		return r, err
	}

	if v > math.MaxUint32 {
		return r, unmarshalOverflow(b[:len(b)-len(r)], uint32Type)
	}

	*(*uint32)(p) = uint32(v)
	return r, nil
}

func (d decoder) decodeUint64(b []byte, p unsafe.Pointer) ([]byte, error) {
	if hasNullPrefix(b) {
		return b[4:], nil
	}

	v, r, err := parseUint(b, uint64Type)
	if err != nil {
		return r, err
	}

	*(*uint64)(p) = v
	return r, nil
}

func (d decoder) decodeFloat32(b []byte, p unsafe.Pointer) ([]byte, error) {
	if hasNullPrefix(b) {
		return b[4:], nil
	}

	v, r, err := parseNumber(b)
	if err != nil {
		return inputError(b, float32Type)
	}

	f, err := strconv.ParseFloat(*(*string)(unsafe.Pointer(&v)), 32)
	if err != nil {
		return inputError(b, float32Type)
	}

	*(*float32)(p) = float32(f)
	return r, nil
}

func (d decoder) decodeFloat64(b []byte, p unsafe.Pointer) ([]byte, error) {
	if hasNullPrefix(b) {
		return b[4:], nil
	}

	v, r, err := parseNumber(b)
	if err != nil {
		return inputError(b, float64Type)
	}

	f, err := strconv.ParseFloat(*(*string)(unsafe.Pointer(&v)), 64)
	if err != nil {
		return inputError(b, float64Type)
	}

	*(*float64)(p) = f
	return r, nil
}

func (d decoder) decodeNumber(b []byte, p unsafe.Pointer) ([]byte, error) {
	if hasNullPrefix(b) {
		return b[4:], nil
	}
	v, r, err := parseNumber(b)
	if err != nil {
		if len(b) != 0 && b[0] == '"' {
			return d.decodeQuotedNumber(b, p)
		}
		return inputError(b, numberType)
	}

	if (d.flags & DontCopyNumber) != 0 {
		*(*Number)(p) = *(*Number)(unsafe.Pointer(&v))
	} else {
		*(*Number)(p) = Number(v)
	}

	return r, nil
}

// decodeQuotedNumber decodes b, a JSON string, into the Number p points to,
// as encoding/json does in Go 1.27: a string that holds a valid JSON number
// is that number, and any other string is an *UnmarshalTypeError that names
// the string as it is in the input, with an error of invalid syntax (#107).
func (d decoder) decodeQuotedNumber(b []byte, p unsafe.Pointer) ([]byte, error) {
	s, r, isNew, err := parseStringUnquote(b, nil)
	if err != nil {
		return r, err
	}
	if _, rest, err := parseNumber(s); err != nil || len(rest) != 0 {
		e := &UnmarshalTypeError{Value: "string " + string(b[:len(b)-len(r)]), Type: numberType}
		return r, unmarshalTypeErrorWithErr(e, strconv.ErrSyntax)
	}
	if isNew || (d.flags&DontCopyNumber) != 0 {
		*(*Number)(p) = *(*Number)(unsafe.Pointer(&s))
	} else {
		*(*Number)(p) = Number(s)
	}
	return r, nil
}

// decodeStringTaggedNumber decodes b into the Number p points to for a
// field with the string option. As in encoding/json in Go 1.27, where
// Number's own method decodes it, the option doesn't add a layer of
// quoting: the value must be null or one JSON string holding a number, so
// "12" is 12, and "\"12\"" and 12 are errors.
func (d decoder) decodeStringTaggedNumber(b []byte, p unsafe.Pointer) ([]byte, error) {
	if hasNullPrefix(b) {
		return b[4:], nil
	}
	if len(b) != 0 && b[0] == '"' {
		return d.decodeQuotedNumber(b, p)
	}
	return inputError(b, numberType)
}

func (d decoder) decodeString(b []byte, p unsafe.Pointer) ([]byte, error) {
	if hasNullPrefix(b) {
		return b[4:], nil
	}

	s, r, isNew, err := parseStringUnquote(b, nil)
	if err != nil {
		if len(b) == 0 || b[0] != '"' {
			return inputError(b, stringType)
		}
		return r, err
	}

	if isNew || (d.flags&DontCopyString) != 0 {
		*(*string)(p) = *(*string)(unsafe.Pointer(&s))
	} else {
		*(*string)(p) = string(s)
	}

	return r, nil
}

func (d decoder) decodeFromString(b []byte, p unsafe.Pointer, decode decodeFunc) ([]byte, error) {
	if hasNullPrefix(b) {
		return decode(d, b, p)
	}

	v, b, _, err := parseStringUnquote(b, nil)
	if err != nil {
		return inputError(v, stringType)
	}

	if v, err = decode(d, v, p); err != nil {
		return b, err
	}

	if v = skipSpaces(v); len(v) != 0 {
		return b, syntaxError(v, "unexpected trailing tokens after string value")
	}

	return b, nil
}

func (d decoder) decodeFromStringToInt(b []byte, p unsafe.Pointer, t reflect.Type, decode decodeFunc) ([]byte, error) {
	if hasPrefix(b, "null") {
		return decode(d, b, p)
	}

	if len(b) > 0 && b[0] != '"' {
		v, r, err := parseNumber(b)
		if err == nil {
			// The encoding/json package will return a *json.UnmarshalTypeError if
			// the input was a floating point number representation, even tho a
			// string is expected here.
			isFloat := true
			switch {
			case bytes.IndexByte(v, '.') >= 0:
			case bytes.IndexByte(v, 'e') >= 0:
			case bytes.IndexByte(v, 'E') >= 0:
			default:
				isFloat = false
			}
			if isFloat {
				_, err := strconv.ParseFloat(*(*string)(unsafe.Pointer(&v)), 64)
				if err != nil {
					return r, unmarshalTypeError(v, t)
				}
			}
		}
		return r, fmt.Errorf("json: invalid use of ,string struct tag, trying to unmarshal unquoted value into int")
	}

	if len(b) > 1 && b[0] == '"' && b[1] == '"' {
		return b, fmt.Errorf("json: invalid use of ,string struct tag, trying to unmarshal \"\" into int")
	}

	v, b, _, err := parseStringUnquote(b, nil)
	if err != nil {
		return inputError(v, t)
	}

	if hasLeadingZeroes(v) {
		// In this context the encoding/json package accepts leading zeroes because
		// it is not constrained by the JSON syntax, remove them so the parsing
		// functions don't return syntax errors.
		u := make([]byte, 0, len(v))
		i := 0

		if i < len(v) && v[i] == '-' || v[i] == '+' {
			u = append(u, v[i])
			i++
		}

		for (i+1) < len(v) && v[i] == '0' && '0' <= v[i+1] && v[i+1] <= '9' {
			i++
		}

		v = append(u, v[i:]...)
	}

	var r []byte
	if r, err = decode(d, v, p); err != nil {
		var e *SyntaxError
		if errors.As(err, &e) {
			if hasPrefix(v, "-") {
				// The standard library interprets sequences of '-' characters
				// as numbers but still returns type errors in this case...
				return b, unmarshalTypeError(v, t)
			}
			return b, fmt.Errorf("json: invalid use of ,string struct tag, trying to unmarshal %q into int", prefix(v))
		}
		// When the input value was a valid number representation we retain the
		// error returned by the decoder.
		if _, _, err2 := parseNumber(v); err2 != nil {
			// When the input value valid JSON we mirror the behavior of the
			// encoding/json package and return a generic error.
			if _, _, err2 = parseValue(v); err2 == nil {
				return b, fmt.Errorf("json: invalid use of ,string struct tag, trying to unmarshal %q into int", prefix(v))
			}
		}
		return b, err
	} else if len(r) != 0 {
		return r, unmarshalTypeError(v, t)
	}

	return b, nil
}

func (d decoder) decodeBytes(b []byte, p unsafe.Pointer) ([]byte, error) {
	return d.decodeBytesOf(b, p, bytesType)
}

// decodeBytesOf decodes into a slice of type t, whose elements are bytes,
// from base64 or a JSON array. Its errors name t. A string that isn't
// valid base64 fails as in encoding/json (Go 1.27): an
// *UnmarshalTypeError wrapping the base64.CorruptInputError.
func (d decoder) decodeBytesOf(b []byte, p unsafe.Pointer, t reflect.Type) ([]byte, error) {
	if hasNullPrefix(b) {
		*(*[]byte)(p) = nil
		return b[4:], nil
	}

	if len(b) < 2 {
		return inputError(b, t)
	}

	if b[0] != '"' {
		// Go 1.7- behavior: bytes slices may be decoded from array of integers.
		if len(b) > 0 && b[0] == '[' {
			return d.decodeSlice(b, p, 1, bytesType, decoder.decodeUint8)
		}
		return inputError(b, t)
	}

	// The input string contains escaped sequences, we need to parse it before
	// decoding it to match the encoding/json package behvaior.
	src, r, _, err := parseStringUnquote(b, nil)
	if err != nil {
		return inputError(b, t)
	}

	dst := make([]byte, base64.StdEncoding.DecodedLen(len(src)))

	n, err := base64.StdEncoding.Decode(dst, src)
	if err != nil {
		return r, unmarshalTypeErrorWithErr(&UnmarshalTypeError{Value: "string", Type: t}, err)
	}

	*(*[]byte)(p) = dst[:n]
	return r, nil
}

// decodeDuration decodes a time.Duration as an int64, as encoding/json
// does: a JSON string fails, as for any integer, and an error names
// time.Duration.
func (d decoder) decodeDuration(b []byte, p unsafe.Pointer) ([]byte, error) {
	if hasNullPrefix(b) {
		return b[4:], nil
	}

	v, r, err := parseInt(b, durationType)
	if err != nil {
		// parseInt reports a malformed number ("123e") as a type error, and
		// leaves a number that overflows unconsumed. As inputError does,
		// report a syntax error first, and return the input after the value.
		_, rest, perr := parseValue(b)
		if perr != nil {
			return rest, perr
		}
		return skipSpaces(rest), err
	}

	*(*time.Duration)(p) = time.Duration(v)
	return r, nil
}

// decodeTime decodes a time.Time from a JSON string as encoding/json does
// (Go 1.27): it unescapes the string and parses it with time.Time's
// UnmarshalText, returning the time package's error as it is. The target
// keeps its value if the time fails to parse.
func (d decoder) decodeTime(b []byte, p unsafe.Pointer) ([]byte, error) {
	if hasNullPrefix(b) {
		return b[4:], nil
	}

	if len(b) == 0 || b[0] != '"' {
		return inputError(b, timeType)
	}

	s, r, _, err := parseStringUnquote(b, nil)
	if err != nil {
		return r, err
	}

	var t time.Time
	if err = t.UnmarshalText(s); err != nil {
		return r, err
	}

	*(*time.Time)(p) = t
	return r, nil
}

func (d decoder) decodeArray(b []byte, p unsafe.Pointer, n int, size uintptr, t reflect.Type, decode decodeFunc) ([]byte, error) {
	if hasNullPrefix(b) {
		return b[4:], nil
	}

	if len(b) < 2 || b[0] != '[' {
		return inputError(b, t)
	}
	input := b
	b = b[1:]

	var err error
	for i := 0; i < n; i++ {
		b = skipSpaces(b)

		if i != 0 {
			if len(b) == 0 {
				return b, syntaxError(b, "unexpected EOF after array element")
			}
			switch b[0] {
			case ',':
				b = skipSpaces(b[1:])
			case ']':
				zeroArrayFrom(p, t, i)
				return b[1:], nil
			default:
				return b, syntaxError(b, "expected ',' after array element but found '%c'", b[0])
			}
		} else if len(b) != 0 && b[0] == ']' {
			zeroArrayFrom(p, t, 0)
			return b[1:], nil
		}

		b, err = decode(d, b, unsafe.Pointer(uintptr(p)+(uintptr(i)*size)))
		if err != nil {
			// As for a slice, the rest is after the array.
			_, r, err2 := parseValue(input)
			if err2 != nil {
				return r, err2
			}
			b = r

			var e *UnmarshalTypeError
			if errors.As(err, &e) {
				e.Struct = t.String() + e.Struct
				e.Field = strconv.Itoa(i) + "." + e.Field
			}
			return b, err
		}
	}

	// The encoding/json package ignores extra elements found when decoding into
	// array types (which have a fixed size).
	for {
		b = skipSpaces(b)

		if len(b) == 0 {
			return b, syntaxError(b, "missing closing ']' in array value")
		}

		switch b[0] {
		case ',':
			b = skipSpaces(b[1:])
		case ']':
			return b[1:], nil
		}

		_, b, err = parseValue(b)
		if err != nil {
			return b, err
		}
	}
}

// zeroArrayFrom zeroes the elements from i of the array of type t that p
// points to: as in encoding/json, a JSON array shorter than a Go array
// leaves the rest of it zero, not as it was (#107).
func zeroArrayFrom(p unsafe.Pointer, t reflect.Type, i int) {
	a := reflect.NewAt(t, p).Elem()
	for ; i < a.Len(); i++ {
		a.Index(i).SetZero()
	}
}

// This is a placeholder used to construct non-nil empty slices.
var empty struct{}

func (d decoder) decodeSlice(b []byte, p unsafe.Pointer, size uintptr, t reflect.Type, decode decodeFunc) ([]byte, error) {
	if hasNullPrefix(b) {
		*(*slice)(p) = slice{}
		return b[4:], nil
	}

	if len(b) < 2 {
		return inputError(b, t)
	}

	if b[0] != '[' {
		// Go 1.7- behavior: fallback to decoding as a []byte if the element
		// type is byte; allow conversions from JSON strings even tho the
		// underlying type implemented unmarshaler interfaces.
		if t.Elem().Kind() == reflect.Uint8 {
			return d.decodeBytesOf(b, p, t)
		}
		return inputError(b, t)
	}

	input := b
	b = b[1:]

	s := (*slice)(p)
	s.len = 0

	var err error
	for {
		b = skipSpaces(b)

		if len(b) != 0 && b[0] == ']' {
			if s.len == 0 {
				// As in encoding/json, an empty JSON array is a new empty
				// slice, not the old one cut to length 0 (#107).
				s.data, s.cap = unsafe.Pointer(&empty), 0
			}
			return b[1:], nil
		}

		if s.len != 0 {
			if len(b) == 0 {
				return b, syntaxError(b, "unexpected EOF after array element")
			}
			if b[0] != ',' {
				return b, syntaxError(b, "expected ',' after array element but found '%c'", b[0])
			}
			b = skipSpaces(b[1:])
		}

		if s.len == s.cap {
			c := s.cap

			if c == 0 {
				c = 10
			} else {
				c *= 2
			}

			*s = extendSlice(t, s, c)
		}

		b, err = decode(d, b, unsafe.Pointer(uintptr(s.data)+(uintptr(s.len)*size)))
		if err != nil {
			_, r, err2 := parseValue(input)
			if err2 != nil {
				return r, err2
			}
			b = r

			var e *UnmarshalTypeError
			if errors.As(err, &e) {
				e.Struct = t.String() + e.Struct
				e.Field = strconv.Itoa(s.len) + "." + e.Field
			}
			return b, err
		}

		s.len++
	}
}

func (d decoder) decodeMap(b []byte, p unsafe.Pointer, t, kt, vt reflect.Type, decodeKey, decodeValue decodeFunc) ([]byte, error) {
	if hasNullPrefix(b) {
		*(*unsafe.Pointer)(p) = nil
		return b[4:], nil
	}

	if len(b) < 2 || b[0] != '{' {
		return inputError(b, t)
	}
	i := 0
	m := reflect.NewAt(t, p).Elem()

	k := reflect.New(kt).Elem()
	v := reflect.New(vt).Elem()

	kptr := (*iface)(unsafe.Pointer(&k)).ptr
	vptr := (*iface)(unsafe.Pointer(&v)).ptr
	input := b

	if m.IsNil() {
		m = reflect.MakeMap(t)
	}

	var err error
	b = b[1:]
	for {
		// SetZero rather than Set from a zero Value made in advance,
		// which for a large type is a large allocation.
		k.SetZero()
		v.SetZero()
		b = skipSpaces(b)

		if len(b) != 0 && b[0] == '}' {
			*(*unsafe.Pointer)(p) = unsafe.Pointer(m.Pointer())
			return b[1:], nil
		}

		if i != 0 {
			if len(b) == 0 {
				return b, syntaxError(b, "unexpected end of JONS input after object field value")
			}
			if b[0] != ',' {
				return b, syntaxError(b, "expected ',' after object field value but found '%c'", b[0])
			}
			b = skipSpaces(b[1:])
		}

		if hasPrefix(b, "null") {
			return b, syntaxError(b, "cannot decode object key string from 'null' value")
		}

		if b, err = decodeKey(d, b, kptr); err != nil {
			return objectKeyError(b, err)
		}
		b = skipSpaces(b)

		if len(b) == 0 {
			return b, syntaxError(b, "unexpected end of JSON input after object field key")
		}
		if b[0] != ':' {
			return b, syntaxError(b, "expected ':' after object field key but found '%c'", b[0])
		}
		b = skipSpaces(b[1:])

		if b, err = decodeValue(d, b, vptr); err != nil {
			_, r, err2 := parseValue(input)
			if err2 != nil {
				return r, err2
			}
			b = r
			var e *UnmarshalTypeError
			if errors.As(err, &e) {
				e.Struct = "map[" + kt.String() + "]" + vt.String() + "{" + e.Struct + "}"
				e.Field = fmt.Sprint(k.Interface()) + "." + e.Field
			}
			return b, err
		}

		m.SetMapIndex(k, v)
		i++
	}
}

func (d decoder) decodeMapStringInterface(b []byte, p unsafe.Pointer) ([]byte, error) {
	if hasNullPrefix(b) {
		*(*unsafe.Pointer)(p) = nil
		return b[4:], nil
	}

	if len(b) < 2 || b[0] != '{' {
		return inputError(b, mapStringInterfaceType)
	}

	m := *(*map[string]interface{})(p)
	if m == nil {
		m = make(map[string]interface{}, 64)
	}

	input := b
	b = b[1:]
	for i := 0; ; i++ {
		var key string
		var val interface{}
		var err error

		b = skipSpaces(b)
		if len(b) != 0 && b[0] == '}' {
			*(*unsafe.Pointer)(p) = *(*unsafe.Pointer)(unsafe.Pointer(&m))
			return b[1:], nil
		}

		b, err = d.preprocessInput(i, b, &key)
		if err != nil {
			return b, err
		}

		b, err = d.decodeInterface(b, unsafe.Pointer(&val))
		if err != nil {
			_, r, err2 := parseValue(input)
			if err2 != nil {
				return r, err2
			}
			b = r
			var e *UnmarshalTypeError
			if errors.As(err, &e) {
				e.Struct = mapStringInterfaceType.String() + e.Struct
				e.Field = key + "." + e.Field
			}
			return b, err
		}

		m[key] = val
	}
}

func (d decoder) decodeMapStringRawMessage(b []byte, p unsafe.Pointer) ([]byte, error) {
	if hasNullPrefix(b) {
		*(*unsafe.Pointer)(p) = nil
		return b[4:], nil
	}

	if len(b) < 2 || b[0] != '{' {
		return inputError(b, mapStringRawMessageType)
	}

	m := *(*map[string]RawMessage)(p)
	if m == nil {
		m = make(map[string]RawMessage, 64)
	}

	input := b
	b = b[1:]
	for i := 0; ; i++ {
		var err error
		var key string
		var val RawMessage

		b = skipSpaces(b)

		if len(b) != 0 && b[0] == '}' {
			*(*unsafe.Pointer)(p) = *(*unsafe.Pointer)(unsafe.Pointer(&m))
			return b[1:], nil
		}

		b, err = d.preprocessInput(i, b, &key)
		if err != nil {
			return b, err
		}

		b, err = d.decodeRawMessage(b, unsafe.Pointer(&val))
		if err != nil {
			_, r, err2 := parseValue(input)
			if err2 != nil {
				return r, err2
			}
			b = r

			var e *UnmarshalTypeError
			if errors.As(err, &e) {
				e.Struct = mapStringRawMessageType.String() + e.Struct
				e.Field = key + "." + e.Field
			}
			return b, err
		}

		m[key] = val
	}
}

func (d decoder) preprocessInput(idx int, b []byte, key *string) ([]byte, error) {
	if idx != 0 {
		if len(b) == 0 {
			return b, syntaxError(b, "unexpected end of JSON input after object field value")
		}
		if b[0] != ',' {
			return b, syntaxError(b, "expected ',' after object field value but found '%c'", b[0])
		}
		b = skipSpaces(b[1:])
	}

	if hasPrefix(b, "null") {
		return b, syntaxError(b, "cannot decode object key string from 'null' value")
	}

	b, err := d.decodeString(b, unsafe.Pointer(key))
	if err != nil {
		return objectKeyError(b, err)
	}
	b = skipSpaces(b)

	if len(b) == 0 {
		return b, syntaxError(b, "unexpected end of JSON input after object field key")
	}
	if b[0] != ':' {
		return b, syntaxError(b, "expected ':' after object field key but found '%c'", b[0])
	}
	b = skipSpaces(b[1:])

	return b, nil
}

func (d decoder) decodeStruct(b []byte, p unsafe.Pointer, st *structType) ([]byte, error) {
	if hasNullPrefix(b) {
		return b[4:], nil
	}

	if len(b) < 2 || b[0] != '{' {
		return inputError(b, st.typ)
	}
	if st.format != nil {
		// As in encoding/json, only an object fails, and the decoding
		// stops there; the object is skipped.
		_, r, err := parseValue(b)
		if err != nil {
			return r, err
		}
		return r, st.format.unmarshalError()
	}

	var err error
	var k []byte
	var i int

	// holds a member's folded name (appendFoldedName), to look up in
	// ficaseIndex when no field's name matches it exactly
	var buf [64]byte
	var key []byte
	input := b

	b = b[1:]
	for {
		b = skipSpaces(b)

		if len(b) != 0 && b[0] == '}' {
			return b[1:], nil
		}

		if i != 0 {
			if len(b) == 0 {
				return b, syntaxError(b, "unexpected end of JSON input after object field value")
			}
			if b[0] != ',' {
				return b, syntaxError(b, "expected ',' after object field value but found '%c'", b[0])
			}
			b = skipSpaces(b[1:])
		}
		i++

		if hasPrefix(b, "null") {
			return b, syntaxError(b, "cannot decode object key string from 'null' value")
		}

		quoted := b
		k, b, _, err = parseStringUnquote(b, nil)
		if err != nil {
			return objectKeyError(b, err)
		}
		quoted = quoted[:len(quoted)-len(b)]
		b = skipSpaces(b)

		if len(b) == 0 {
			return b, syntaxError(b, "unexpected end of JSON input after object field key")
		}
		if b[0] != ':' {
			return b, syntaxError(b, "expected ':' after object field key but found '%c'", b[0])
		}
		b = skipSpaces(b[1:])

		f := st.fieldsIndex[string(k)]

		if f == nil && (d.flags&DontMatchCaseInsensitiveStructFields) == 0 {
			key = appendFoldedName(buf[:0], k)
			f = st.ficaseIndex[string(key)]
		}

		if f == nil {
			if st.fallback != nil {
				// A member no field matches goes to the struct's catch-all
				// field, even with DisallowUnknownFields, as in
				// encoding/json (#103).
				if b, err = d.decodeFallbackMember(b, p, st.fallback, k, quoted); err != nil {
					return structMemberError(input, st, k, err)
				}
				continue
			}
			if (d.flags & DisallowUnknownFields) != 0 {
				return b, fmt.Errorf("json: unknown field %q", k)
			}
			if _, b, err = parseValue(b); err != nil {
				return b, err
			}
			continue
		}

		if b, err = f.codec.decode(d, b, unsafe.Pointer(uintptr(p)+f.offset)); err != nil {
			return structMemberError(input, st, k, err)
		}
	}
}

// structMemberError returns err, from decoding the value of the member
// named k of the struct st, which starts input, with the rest of the input
// after the struct, and with the member's name added to an
// *UnmarshalTypeError.
func structMemberError(input []byte, st *structType, k []byte, err error) ([]byte, error) {
	_, r, err2 := parseValue(input)
	if err2 != nil {
		return r, err2
	}

	var e *UnmarshalTypeError
	if errors.As(err, &e) {
		e.Struct = st.typ.String() + e.Struct
		e.Field = string(k) + "." + e.Field
	}
	return r, err
}

func (d decoder) decodeEmbeddedStructPointer(b []byte, p unsafe.Pointer, t reflect.Type, unexported bool, offset uintptr, decode decodeFunc) ([]byte, error) {
	v := *(*unsafe.Pointer)(p)

	if v == nil {
		if unexported {
			return nil, fmt.Errorf("json: cannot set embedded pointer to unexported struct: %s", t)
		}
		v = unsafe.Pointer(reflect.New(t).Pointer())
		*(*unsafe.Pointer)(p) = v
	}

	return decode(d, b, unsafe.Pointer(uintptr(v)+offset))
}

func (d decoder) decodePointer(b []byte, p unsafe.Pointer, t reflect.Type, decode decodeFunc) ([]byte, error) {
	if hasNullPrefix(b) {
		pp := *(*unsafe.Pointer)(p)
		if pp != nil && t.Kind() == reflect.Pointer {
			return decode(d, b, pp)
		}
		*(*unsafe.Pointer)(p) = nil
		return b[4:], nil
	}

	v := *(*unsafe.Pointer)(p)
	if v == nil {
		v = unsafe.Pointer(reflect.New(t).Pointer())
		*(*unsafe.Pointer)(p) = v
	}

	return decode(d, b, v)
}

func (d decoder) decodeInterface(b []byte, p unsafe.Pointer) ([]byte, error) {
	val := *(*interface{})(p)
	*(*interface{})(p) = nil

	// As in encoding/json, an interface that holds a nil pointer is decoded
	// into as if it were nil, rather than through the pointer (#107).
	if t := reflect.TypeOf(val); t != nil && t.Kind() == reflect.Pointer && !reflect.ValueOf(val).IsNil() {
		if t.Elem().Kind() != reflect.Pointer && hasNullPrefix(b) {
			// encoding/json nils the interface for null.
			*(*interface{})(p) = nil
			return b[4:], nil
		}

		parsedBytes, err := Parse(b, val, d.flags)
		// As in encoding/json, the interface keeps a non-nil pointer even
		// when decoding into it fails.
		if err == nil || !reflect.ValueOf(val).IsNil() {
			*(*interface{})(p) = val
		}
		return parsedBytes, err
	}

	v, b, err := parseValue(b)
	if err != nil {
		return b, err
	}

	switch v[0] {
	case '{':
		m := make(map[string]interface{})
		v, err = d.decodeMapStringInterface(v, unsafe.Pointer(&m))
		val = m

	case '[':
		a := make([]interface{}, 0, 10)
		v, err = d.decodeSlice(v, unsafe.Pointer(&a), unsafe.Sizeof(a[0]), sliceInterfaceType, decoder.decodeInterface)
		val = a

	case '"':
		s := ""
		v, err = d.decodeString(v, unsafe.Pointer(&s))
		val = s

	case 'n':
		v, err = d.decodeNull(v, nil)
		val = nil

	case 't', 'f':
		x := false
		v, err = d.decodeBool(v, unsafe.Pointer(&x))
		val = x

	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		if (d.flags & UseNumber) != 0 {
			n := Number("")
			v, err = d.decodeNumber(v, unsafe.Pointer(&n))
			val = n
		} else {
			f := 0.0
			v, err = d.decodeFloat64(v, unsafe.Pointer(&f))
			val = f
		}

	default:
		return b, syntaxError(v, "expected token but found '%c'", v[0])
	}

	if err != nil {
		return b, err
	}

	if v = skipSpaces(v); len(v) != 0 {
		return b, syntaxError(v, "unexpected trailing trailing tokens after json value")
	}

	*(*interface{})(p) = val
	return b, nil
}

func (d decoder) decodeMaybeEmptyInterface(b []byte, p unsafe.Pointer, t reflect.Type) ([]byte, error) {
	if t.NumMethod() == 0 {
		// A named empty interface has the layout of interface{}, and is
		// decoded as interface{} is, as in encoding/json (#107).
		return d.decodeInterface(b, p)
	}

	if hasNullPrefix(b) {
		*(*interface{})(p) = nil
		return b[4:], nil
	}

	// An interface with methods is decoded into only through a non-nil
	// pointer it holds; anything else is an error, as in encoding/json.
	if x := reflect.NewAt(t, p).Elem(); !x.IsNil() {
		if e := x.Elem(); e.Kind() == reflect.Pointer && !e.IsNil() {
			return Parse(b, e.Interface(), d.flags)
		}
	}

	return d.decodeUnmarshalTypeError(b, p, t)
}

func (d decoder) decodeUnmarshalTypeError(b []byte, _ unsafe.Pointer, t reflect.Type) ([]byte, error) {
	v, b, err := parseValue(b)
	if err != nil {
		return b, err
	}
	return b, &UnmarshalTypeError{
		Value: string(v),
		Type:  t,
	}
}

func (d decoder) decodeRawMessage(b []byte, p unsafe.Pointer) ([]byte, error) {
	v, r, err := parseValue(b)
	if err != nil {
		return inputError(b, rawMessageType)
	}

	if (d.flags & DontCopyRawMessage) == 0 {
		v = append(make([]byte, 0, len(v)), v...)
	}

	*(*RawMessage)(p) = json.RawMessage(v)
	return r, err
}

func (d decoder) decodeJSONUnmarshaler(b []byte, p unsafe.Pointer, t reflect.Type, pointer bool) ([]byte, error) {
	v, b, err := parseValue(b)
	if err != nil {
		return b, err
	}

	// null leaves a pointer as it is, as decodePointer sets it, but is
	// passed to the method of an addressable value whose pointer has it, as
	// in encoding/json (#107).
	if len(v) != 0 && v[0] == 'n' && !pointer {
		return b, nil
	}

	u := reflect.NewAt(t, p)
	if !pointer {
		u = u.Elem()
		t = t.Elem()
	}
	if u.IsNil() {
		u.Set(reflect.New(t))
	}
	um, _ := u.Interface().(Unmarshaler)
	return b, um.UnmarshalJSON(v)
}

func (d decoder) decodeTextUnmarshaler(b []byte, p unsafe.Pointer, t reflect.Type, pointer bool) ([]byte, error) {
	var value string

	v, b, err := parseValue(b)
	if err != nil {
		return b, err
	}
	if len(v) == 0 {
		return inputError(v, t)
	}

	switch v[0] {
	case 'n':
		_, _, err := parseNull(v)
		return b, err
	case '"':
		s, _, _, err := parseStringUnquote(v, nil)
		if err != nil {
			return b, err
		}
		u := reflect.NewAt(t, p)
		if !pointer {
			u = u.Elem()
			t = t.Elem()
		}
		if u.IsNil() {
			u.Set(reflect.New(t))
		}
		tu, _ := u.Interface().(encoding.TextUnmarshaler)
		return b, tu.UnmarshalText(s)
	case '{':
		value = valueObject
	case '[':
		value = "array"
	case 't':
		value = "true"
	case 'f':
		value = "false"
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		value = "number"
	}

	return b, &UnmarshalTypeError{Value: value, Type: reflect.PointerTo(t)}
}
