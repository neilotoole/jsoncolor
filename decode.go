package jsoncolor

import (
	"encoding"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	return d.inputError(b, nullType)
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
		return d.inputError(b, boolType)
	}
}

func (d decoder) decodeInt(b []byte, p unsafe.Pointer) ([]byte, error) {
	if hasNullPrefix(b) {
		return b[4:], nil
	}

	v, r, err := parseInt(b, intType, d.depth())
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

	v, r, err := parseInt(b, int8Type, d.depth())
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

	v, r, err := parseInt(b, int16Type, d.depth())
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

	v, r, err := parseInt(b, int32Type, d.depth())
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

	v, r, err := parseInt(b, int64Type, d.depth())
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

	v, r, err := parseUint(b, uintType, d.depth())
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

	v, r, err := parseUint(b, uintptrType, d.depth())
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

	v, r, err := parseUint(b, uint8Type, d.depth())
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

	v, r, err := parseUint(b, uint16Type, d.depth())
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

	v, r, err := parseUint(b, uint32Type, d.depth())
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

	v, r, err := parseUint(b, uint64Type, d.depth())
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
		return d.inputError(b, float32Type)
	}

	f, err := strconv.ParseFloat(*(*string)(unsafe.Pointer(&v)), 32)
	if err != nil {
		return d.inputError(b, float32Type)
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
		return d.inputError(b, float64Type)
	}

	f, err := strconv.ParseFloat(*(*string)(unsafe.Pointer(&v)), 64)
	if err != nil {
		return d.inputError(b, float64Type)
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
		return d.inputError(b, numberType)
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
	// Any other value is an *UnmarshalTypeError naming its kind, as for
	// another type with the option (see decodeStringOption).
	v, r, err := d.parseValue(b)
	if err != nil {
		return r, err
	}
	return r, &UnmarshalTypeError{Value: jsonKindName(v[0]), Type: numberType}
}

func (d decoder) decodeString(b []byte, p unsafe.Pointer) ([]byte, error) {
	if hasNullPrefix(b) {
		return b[4:], nil
	}

	s, r, isNew, err := parseStringUnquote(b, nil)
	if err != nil {
		if len(b) == 0 || b[0] != '"' {
			return d.inputError(b, stringType)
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

// decodeInterfaceKey decodes b, a JSON string, into the map key of an
// interface type without methods at p: the key is the string.
func (d decoder) decodeInterfaceKey(b []byte, p unsafe.Pointer) ([]byte, error) {
	var s string
	r, err := d.decodeString(b, unsafe.Pointer(&s))
	if err == nil {
		*(*any)(p) = s
	}
	return r, err
}

// decodeUnsupportedMapKey reports that b, a JSON string, can't be decoded
// into a map key of type t, as encoding/json does.
func (d decoder) decodeUnsupportedMapKey(b []byte, t reflect.Type) ([]byte, error) {
	_, r, err := parseString(b)
	if err != nil {
		return r, err
	}
	return r, &UnmarshalTypeError{Value: valueString, Type: t}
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
		return d.inputError(b, t)
	}

	if b[0] != '"' {
		// Go 1.7- behavior: bytes slices may be decoded from array of integers.
		if len(b) > 0 && b[0] == '[' {
			return d.decodeSlice(b, p, 1, t, decoder.decodeUint8)
		}
		return d.inputError(b, t)
	}

	// The input string contains escaped sequences, we need to parse it before
	// decoding it to match the encoding/json package behvaior.
	src, r, _, err := parseStringUnquote(b, nil)
	if err != nil {
		return d.inputError(b, t)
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

	v, r, err := parseInt(b, durationType, d.depth())
	if err != nil {
		// parseInt reports a malformed number ("123e") as a type error, and
		// leaves a number that overflows unconsumed. As inputError does,
		// report a syntax error first, and return the input after the value.
		_, rest, perr := d.parseValue(b)
		if perr != nil {
			return rest, perr
		}
		return rest, err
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
		return d.inputError(b, timeType)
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
		return d.inputError(b, t)
	}
	inner, err := d.enter(b)
	if err != nil {
		return b, err
	}
	input := b
	b = b[1:]

	// first is the first error from an element, which doesn't stop the
	// decoding (see stopsDecoding).
	var first error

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
				return b[1:], first
			default:
				return b, syntaxError(b, "expected ',' after array element but found '%c'", b[0])
			}
		} else if len(b) != 0 && b[0] == ']' {
			zeroArrayFrom(p, t, 0)
			return b[1:], first
		}

		value := b
		b, err = decode(inner, b, unsafe.Pointer(uintptr(p)+(uintptr(i)*size)))
		if err != nil {
			err = typedError(err, t.Elem())
			at := errorAt(value, b)
			if stopsDecoding(err) {
				// As for a slice, the rest is after the array.
				var serr error
				if b, serr = d.afterError(input, b, err); serr != nil {
					return b, serr
				}
				return b, giveWay(withTypeErrorPath(err, strconv.Itoa(i), at), first)
			}
			if first == nil {
				first = withTypeErrorPath(err, strconv.Itoa(i), at)
			}
		}
	}

	// The encoding/json package ignores extra elements found when decoding into
	// array types (which have a fixed size). Each is after a comma, but for
	// the first of an array of length zero, which is after the bracket.
	for initial := n == 0; ; initial = false {
		b = skipSpaces(b)

		if len(b) == 0 {
			return b, syntaxError(b, "missing closing ']' in array value")
		}

		switch {
		case b[0] == ']':
			return b[1:], first
		case b[0] == ',' && !initial:
			b = skipSpaces(b[1:])
		case !initial:
			return b, syntaxError(b, "expected ',' after array element but found '%c'", b[0])
		}

		_, b, err = inner.parseValue(b)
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
		return d.inputError(b, t)
	}

	if b[0] != '[' {
		// Go 1.7- behavior: fallback to decoding as a []byte if the element
		// type is byte; allow conversions from JSON strings even tho the
		// underlying type implemented unmarshaler interfaces.
		if t.Elem().Kind() == reflect.Uint8 {
			return d.decodeBytesOf(b, p, t)
		}
		return d.inputError(b, t)
	}

	input := b
	inner, err := d.enter(b)
	if err != nil {
		return b, err
	}
	b = b[1:]

	s := (*slice)(p)
	s.len = 0

	// first is the first error from an element, which doesn't stop the
	// decoding (see stopsDecoding).
	var first error

	for {
		b = skipSpaces(b)

		if len(b) != 0 && b[0] == ']' {
			if s.len == 0 {
				// As in encoding/json, an empty JSON array is a new empty
				// slice, not the old one cut to length 0 (#107).
				s.data, s.cap = unsafe.Pointer(&empty), 0
			}
			return b[1:], first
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

		value := b
		b, err = decode(inner, b, unsafe.Pointer(uintptr(s.data)+(uintptr(s.len)*size)))
		if err != nil {
			err = typedError(err, t.Elem())
			at := errorAt(value, b)
			if stopsDecoding(err) {
				// The element is kept, as far as its decoding got, as in
				// encoding/json.
				i := s.len
				s.len++
				var serr error
				if b, serr = d.afterError(input, b, err); serr != nil {
					return b, serr
				}
				return b, giveWay(withTypeErrorPath(err, strconv.Itoa(i), at), first)
			}
			// The element is kept, as far as its decoding got.
			if first == nil {
				first = withTypeErrorPath(err, strconv.Itoa(s.len), at)
			}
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
		return d.inputError(b, t)
	}
	inner, err := d.enter(b)
	if err != nil {
		return b, err
	}
	i := 0
	m := reflect.NewAt(t, p).Elem()

	k := reflect.New(kt).Elem()
	v := reflect.New(vt).Elem()

	kptr := (*iface)(unsafe.Pointer(&k)).ptr
	vptr := (*iface)(unsafe.Pointer(&v)).ptr
	input := b

	if m.IsNil() {
		// As in encoding/json, the map is made before its first member,
		// and kept if the decoding stops partway.
		m = reflect.MakeMap(t)
		*(*unsafe.Pointer)(p) = unsafe.Pointer(m.Pointer())
	}

	// first is the first error from a key or a value, which doesn't stop
	// the decoding (see stopsDecoding).
	var first error

	b = b[1:]
	for {
		// SetZero rather than Set from a zero Value made in advance,
		// which for a large type is a large allocation.
		k.SetZero()
		v.SetZero()
		b = skipSpaces(b)

		if len(b) != 0 && b[0] == '}' {
			return b[1:], first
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

		if err = mapKeyStart(b); err != nil {
			return b, err
		}
		key := b
		b, err = decodeKey(inner, b, kptr)
		if err != nil && stopsDecoding(err) {
			// As for a value, below: the rest of the object is skipped, or
			// a syntax error in it reported instead.
			var serr error
			if b, serr = d.afterError(input, b, err); serr != nil {
				return b, serr
			}
			return b, giveWay(err, first)
		}
		keyErr := err
		keyAt := b
		if b, err = mapKeyEnd(b); err != nil {
			return b, err
		}
		i++

		if keyErr != nil {
			// As in encoding/json, a key that fails is skipped, and its
			// value with it. Its error's path ends at the key, and its
			// offset is past it.
			if first == nil {
				first = mapMemberError(keyErr, key, keyAt)
			}
			if _, b, err = inner.parseValue(b); err != nil {
				return b, err
			}
			continue
		}

		value := b
		if b, err = decodeValue(inner, b, vptr); err != nil {
			err = typedError(err, vt)
			if stopsDecoding(err) {
				// The value is set, as far as its decoding got, as in
				// encoding/json.
				m.SetMapIndex(k, v)
				return d.mapValueStop(input, b, err, first, key, errorAt(value, b))
			}
			// The value is set, as far as its decoding got.
			if first == nil {
				first = mapMemberError(err, key, errorAt(value, b))
			}
		}

		m.SetMapIndex(k, v)
	}
}

// mapKeyStart returns the syntax error for b, the input where the key of a
// map's member is expected, if it doesn't start with one.
func mapKeyStart(b []byte) error {
	if hasPrefix(b, "null") {
		return syntaxError(b, "cannot decode object key string from 'null' value")
	}
	if len(b) == 0 {
		return unexpectedEOF(b)
	}
	if b[0] != '"' {
		return syntaxError(b, "invalid character '%c' looking for beginning of object key", b[0])
	}
	return nil
}

// mapKeyEnd returns the input after the ':' that follows the key of a
// map's member, b being the input after the key, or the syntax error for
// b if there is no ':'.
func mapKeyEnd(b []byte) ([]byte, error) {
	b = skipSpaces(b)
	if len(b) == 0 {
		return b, syntaxError(b, "unexpected end of JSON input after object field key")
	}
	if b[0] != ':' {
		return b, syntaxError(b, "expected ':' after object field key but found '%c'", b[0])
	}
	return skipSpaces(b[1:]), nil
}

// mapValueStop returns what decodeMap returns for err, from decoding the
// value of the member whose key starts key, in the map at the start of
// input, which stops the decoding, where b is where decoding stopped (see
// structMemberError). first is the first error from a member before it,
// and at is as for mapMemberError.
func (d decoder) mapValueStop(input, b []byte, err, first error, key, at []byte) ([]byte, error) {
	r, serr := d.afterError(input, b, err)
	if serr != nil {
		return r, serr
	}
	if !givesWay(err, first) {
		err = mapMemberError(err, key, at)
	}
	return r, giveWay(err, first)
}

// mapMemberError returns err, from decoding the key or the value of the
// member of a map whose key, a JSON string, starts key, with the key, as
// in the input, added to the path of an *UnmarshalTypeError (see
// withTypeErrorPath), and at, the input after the point its Offset gives.
func mapMemberError(err error, key, at []byte) error {
	if !hasTypeErrorPath(err) {
		// Only then: the key is unquoted for it.
		return err
	}
	name, _, _, _ := parseStringUnquote(key, nil)
	return withTypeErrorPath(err, string(name), at)
}

func (d decoder) decodeMapStringInterface(b []byte, p unsafe.Pointer) ([]byte, error) {
	if hasNullPrefix(b) {
		*(*unsafe.Pointer)(p) = nil
		return b[4:], nil
	}

	if len(b) < 2 || b[0] != '{' {
		return d.inputError(b, mapStringInterfaceType)
	}
	inner, err := d.enter(b)
	if err != nil {
		return b, err
	}

	m := *(*map[string]interface{})(p)
	if m == nil {
		// As for any map (see decodeMap), it's kept if the decoding stops
		// partway.
		m = make(map[string]interface{}, 64)
		*(*map[string]interface{})(p) = m
	}

	input := b
	b = b[1:]

	// first is the first error from a value, which doesn't stop the
	// decoding (see stopsDecoding).
	var first error

	for i := 0; ; i++ {
		var key string
		var val interface{}

		b = skipSpaces(b)
		if len(b) != 0 && b[0] == '}' {
			return b[1:], first
		}

		b, err = d.preprocessInput(i, b, &key)
		if err != nil {
			return b, err
		}

		value := b
		b, err = inner.decodeInterface(b, unsafe.Pointer(&val))
		if err != nil {
			at := errorAt(value, b)
			if stopsDecoding(err) {
				var serr error
				if b, serr = d.afterError(input, b, err); serr != nil {
					return b, serr
				}
				return b, giveWay(withTypeErrorPath(err, key, at), first)
			}
			// The value is set, as far as its decoding got.
			if first == nil {
				first = withTypeErrorPath(err, key, at)
			}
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
		return d.inputError(b, mapStringRawMessageType)
	}
	inner, err := d.enter(b)
	if err != nil {
		return b, err
	}

	m := *(*map[string]RawMessage)(p)
	if m == nil {
		m = make(map[string]RawMessage, 64)
	}

	input := b
	b = b[1:]
	for i := 0; ; i++ {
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

		value := b
		b, err = inner.decodeRawMessage(b, unsafe.Pointer(&val))
		if err != nil {
			at := errorAt(value, b)
			var serr error
			if b, serr = d.afterError(input, b, err); serr != nil {
				return b, serr
			}

			return b, withTypeErrorPath(err, key, at)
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
		return d.inputError(b, st.typ)
	}
	if st.format != nil {
		// As in encoding/json, only an object fails, and the decoding
		// stops there (see stopError); the object is skipped.
		_, r, err := d.parseValue(b)
		if err != nil {
			return r, err
		}
		return r, &stopError{err: st.format.unmarshalError()}
	}

	inner, err := d.enter(b)
	if err != nil {
		return b, err
	}
	var k []byte
	var i int

	// holds a member's folded name (appendFoldedName), to look up in
	// ficaseIndex when no field's name matches it exactly
	var buf [64]byte
	var key []byte
	input := b

	// first is the first error from a member, which doesn't stop the
	// decoding (see stopsDecoding).
	var first error

	b = b[1:]
	for {
		b = skipSpaces(b)

		if len(b) != 0 && b[0] == '}' {
			return b[1:], first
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

		value := b
		switch {
		case f != nil:
			b, err = f.codec.decode(inner, b, unsafe.Pointer(uintptr(p)+f.offset))
		case st.fallback != nil:
			// A member no field matches goes to the struct's catch-all
			// field, even with DisallowUnknownFields, as in encoding/json
			// (#103).
			b, err = inner.decodeFallbackMember(b, p, st.fallback, k, quoted)
		default:
			if _, b, err = inner.parseValue(b); err != nil {
				return b, err
			}
			if (d.flags & DisallowUnknownFields) != 0 {
				// As in encoding/json, the member is skipped, and the rest
				// decoded.
				err = fmt.Errorf("json: unknown field %q", k)
			}
		}
		if err == nil {
			continue
		}
		at := errorAt(value, b)
		switch {
		case err == errEmbeddedPointer: //nolint:errorlint // never wrapped
			// encoding/json gives the offset of the value, not past it.
			err, at = embeddedPointerError(value, st), value
		case f != nil:
			err = typedError(err, f.typ)
		case st.fallback != nil && !st.fallback.raw:
			err = typedError(err, st.fallback.elemType)
		}
		if stopsDecoding(err) {
			return d.structMemberError(input, b, k, at, err, first)
		}
		if first == nil {
			first = withTypeErrorPath(err, string(k), at)
		}
	}
}

// structMemberError returns err, from decoding the value of the member
// named k of the struct that starts input, and which stops the decoding,
// with the input to return (see afterError), and with the member's name
// added to the path of an *UnmarshalTypeError, whose offset at gives (see
// withTypeErrorPath); or first, the first error from a member before it,
// if err gives way to it (see giveWay). b is where decoding stopped.
func (d decoder) structMemberError(input, b, k, at []byte, err, first error) ([]byte, error) {
	r, serr := d.afterError(input, b, err)
	if serr != nil {
		return r, serr
	}
	return r, giveWay(withTypeErrorPath(err, string(k), at), first)
}

// decodeEmbeddedStructPointer decodes b into the field at offset in the
// struct of type t that p points to the pointer to, which is embedded,
// allocating it if it's nil. If it's nil and t is unexported, it can't be
// allocated: the value is skipped, and the error is errEmbeddedPointer.
func (d decoder) decodeEmbeddedStructPointer(b []byte, p unsafe.Pointer, t reflect.Type, unexported bool, offset uintptr, decode decodeFunc) ([]byte, error) {
	v := *(*unsafe.Pointer)(p)

	if v == nil {
		if unexported {
			_, r, err := d.parseValue(b)
			if err != nil {
				return r, err
			}
			return r, errEmbeddedPointer
		}
		v = unsafe.Pointer(reflect.New(t).Pointer())
		*(*unsafe.Pointer)(p) = v
	}

	return decode(d, b, unsafe.Pointer(uintptr(v)+offset))
}

func (d decoder) decodePointer(b []byte, p unsafe.Pointer, t reflect.Type, decode decodeFunc) ([]byte, error) {
	if hasNullPrefix(b) {
		// null sets the pointer to nil, as in encoding/json, even one to a
		// non-nil pointer, which jsoncolor once followed to set the
		// innermost pointer to nil instead.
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

		parsedBytes, err := d.parse(b, val, false, false)
		// As in encoding/json, the interface keeps a non-nil pointer even
		// when decoding into it fails.
		if err == nil || !reflect.ValueOf(val).IsNil() {
			*(*interface{})(p) = val
		}
		return parsedBytes, err
	}

	// The value is parsed first, which checks it, unless it's an object or
	// array within one decoded here: parsing each nested value again took
	// time quadratic in the depth. A scalar, which nests nothing, is
	// parsed. Either way it's decoded from the input, which runs on past
	// it to the end, so that the decoders' errors give the input after
	// the value as the rest of the whole input (see typeErrorAt).
	var err error
	v := b
	checked := d.flags&decodeChecked != 0 && len(b) != 0 && (b[0] == '{' || b[0] == '[')
	if !checked {
		if _, b, err = d.parseValue(b); err != nil {
			// The interface keeps its value, as in encoding/json and in
			// json/v2's own Unmarshal, which read the whole value first.
			*(*interface{})(p) = val
			return b, err
		}
		d.flags |= decodeChecked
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

	if err != nil && stopsDecoding(err) {
		return b, err
	}
	// As in encoding/json, the value is set as far as its decoding got: a
	// number that doesn't fit a float64 is 0. v is the input after it.
	*(*interface{})(p) = val
	return v, err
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
			return d.parse(b, e.Interface(), false, false)
		}
	}

	// As in encoding/json, the error's offset is that of the value, not
	// past it.
	r, err := d.decodeUnmarshalTypeError(b, p, t)
	return r, typeErrorAt(err, b)
}

func (d decoder) decodeUnmarshalTypeError(b []byte, _ unsafe.Pointer, t reflect.Type) ([]byte, error) {
	v, b, err := d.parseValue(b)
	if err != nil {
		return b, err
	}
	return b, unmarshalTypeError(v, t)
}

func (d decoder) decodeRawMessage(b []byte, p unsafe.Pointer) ([]byte, error) {
	v, r, err := d.parseValue(b)
	if err != nil {
		if isDecodeDepthError(err) {
			return r, err
		}
		return d.inputError(b, rawMessageType)
	}

	if (d.flags & DontCopyRawMessage) == 0 {
		v = append(make([]byte, 0, len(v)), v...)
	} else {
		// The input itself, capped, so that appending to it doesn't write
		// over the input after it (#156).
		v = v[:len(v):len(v)]
	}

	*(*RawMessage)(p) = json.RawMessage(v)
	return r, err
}

// decodeJSONUnmarshaler decodes b with the UnmarshalJSON method of *T,
// where T is t and p points to a T. The method is called for null too, as
// in encoding/json: a pointer is set to nil by decodePointer before this
// is reached (#107).
func (d decoder) decodeJSONUnmarshaler(b []byte, p unsafe.Pointer, t reflect.Type) ([]byte, error) {
	v, b, err := d.parseValue(b)
	if err != nil {
		return b, err
	}

	x := reflect.NewAt(t, p).Interface()
	um, _ := x.(Unmarshaler)
	// Capped, as encoding/json's is: a method that appends to v would
	// otherwise write over the input after it, which is still to decode.
	in := v[:len(v):len(v)]
	if d.doc.guardsInput() {
		// A copy: the method may change what it gets, which a document
		// decoder may yet read.
		in = append([]byte(nil), v...)
	}
	return b, d.methodErr(x, unsupportedMethodErr(um.UnmarshalJSON(in), "UnmarshalJSON"))
}

// methodError holds an error that a value's own decoding method returned:
// UnmarshalJSON, UnmarshalText or UnmarshalJSONFrom. encoding/json (Go
// 1.27) returns such an error as it is. So methodError has no Unwrap
// method: the decoders that add the path of a struct field, an element or
// a map key to an *UnmarshalTypeError don't find one inside it, and don't
// change an error that the method may return again, or return to other
// goroutines (#125). Parse returns the error it holds.
type methodError struct {
	err error

	// atEnd reports that err is jsoncolor's *SyntaxError for io.EOF from a
	// method, whose offset is the end of the input, which Parse sets.
	atEnd bool

	// returned reports that err is the error the method returned, which
	// Parse converts as encoding/json does if it is a *jsonv2.SemanticError
	// (see methodSemanticError). It isn't set for an error that came from a
	// reader, through a jsontext.Decoder's error (see methodStopError),
	// which encoding/json returns as it is.
	returned bool
}

func (e *methodError) Error() string { return e.err.Error() }

// unsupportedMethodErr returns err, from the UnmarshalJSON or UnmarshalText
// method named method, or instead, if it is errors.ErrUnsupported or wraps
// it, as one a *jsonv2.SemanticError's Err may, the error encoding/json (Go
// 1.27) returns in its place, before any conversion: a new one each time,
// with json/v2's message (#154). Only UnmarshalJSONFrom may decline with
// errors.ErrUnsupported.
func unsupportedMethodErr(err error, method string) error {
	if err != nil && errors.Is(err, errors.ErrUnsupported) {
		return errors.New(method + " method may not return errors.ErrUnsupported")
	}
	return err
}

// methodErr returns err, an error from the decoding method of x, a pointer
// to the value being decoded, as the decoders return it, or nil if err is
// nil. As encoding/json (Go 1.27) treats it:
//
//   - io.EOF itself means the value ended early: it's the *SyntaxError for
//     that, in a *methodError, which doesn't stop the decoding as a syntax
//     error in the input does (see stopsDecoding).
//   - A syntax or I/O error from a jsontext.Decoder stops the decoding,
//     with jsoncolor's own error for it (see methodStopError).
//   - Any other error is returned as it is, in a *methodError, marked as
//     the one the method returned. If it's a *jsonv2.SemanticError and
//     the error Parse returns, Parse converts it, as encoding/json does
//     (see methodSemanticError).
//
// An error from UnmarshalJSON or UnmarshalText that is or wraps
// errors.ErrUnsupported has already been replaced (see
// unsupportedMethodErr).
func (d decoder) methodErr(x any, err error) error {
	switch err {
	case nil:
		return nil
	case io.EOF: //nolint:errorlint // encoding/json converts only io.EOF itself
		// Its offset there is the end of the input, which isn't known
		// here: Parse sets it (see methodError).
		return &methodError{err: newSyntaxError("unexpected end of JSON input", 0), atEnd: true}
	}
	if serr := d.methodStopError(x, err); serr != nil {
		return serr
	}
	return &methodError{err: err, returned: true}
}

// decodeTextUnmarshaler decodes b, a JSON string, with the UnmarshalText
// method of *T, where T is t and p points to a T. null leaves the T as it
// is.
func (d decoder) decodeTextUnmarshaler(b []byte, p unsafe.Pointer, t reflect.Type) ([]byte, error) {
	v, b, err := d.parseValue(b)
	if err != nil {
		return b, err
	}
	if len(v) == 0 {
		return d.inputError(v, t)
	}

	switch v[0] {
	case 'n':
		_, _, err := parseNull(v)
		return b, err
	case '"':
		s, _, isNew, err := parseStringUnquote(v, nil)
		if err != nil {
			return b, err
		}
		if !isNew && d.doc.guardsInput() {
			// A copy, as for UnmarshalJSON (see decodeJSONUnmarshaler).
			s = append([]byte(nil), s...)
		}
		x := reflect.NewAt(t, p).Interface()
		tu, _ := x.(encoding.TextUnmarshaler)
		// Capped, as for UnmarshalJSON (see decodeJSONUnmarshaler).
		return b, d.methodErr(x, unsupportedMethodErr(tu.UnmarshalText(s[:len(s):len(s)]), "UnmarshalText"))
	}

	// As encoding/json reports it: the type itself, with the reason.
	return b, unmarshalTypeErrorWithReason(&UnmarshalTypeError{Value: typeErrorValue(v, nil), Type: t},
		"JSON value must be string type")
}
