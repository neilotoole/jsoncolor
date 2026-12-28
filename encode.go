package jsoncolor

import (
	"bytes"
	"encoding"
	"encoding/base64"
	stdjson "encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"
	"unsafe"
)

const hex = "0123456789abcdef"

func (e encoder) encodeNull(b []byte, _ unsafe.Pointer) ([]byte, error) {
	return appendNull(b, e.clrs), nil
}

func (e encoder) encodeBool(b []byte, p unsafe.Pointer) ([]byte, error) {
	return appendBool(b, e.clrs, *(*bool)(p)), nil
}

func (e encoder) encodeInt(b []byte, p unsafe.Pointer) ([]byte, error) {
	if e.clrs == nil {
		return appendInt(b, int64(*(*int)(p))), nil
	}
	return appendInt64(b, e.clrs, int64(*(*int)(p))), nil
}

func (e encoder) encodeInt8(b []byte, p unsafe.Pointer) ([]byte, error) {
	if e.clrs == nil {
		return appendInt(b, int64(*(*int8)(p))), nil
	}
	return appendInt64(b, e.clrs, int64(*(*int8)(p))), nil
}

func (e encoder) encodeInt16(b []byte, p unsafe.Pointer) ([]byte, error) {
	if e.clrs == nil {
		return appendInt(b, int64(*(*int16)(p))), nil
	}
	return appendInt64(b, e.clrs, int64(*(*int16)(p))), nil
}

func (e encoder) encodeInt32(b []byte, p unsafe.Pointer) ([]byte, error) {
	if e.clrs == nil {
		return appendInt(b, int64(*(*int32)(p))), nil
	}
	return appendInt64(b, e.clrs, int64(*(*int32)(p))), nil
}

func (e encoder) encodeInt64(b []byte, p unsafe.Pointer) ([]byte, error) {
	if e.clrs == nil {
		return appendInt(b, *(*int64)(p)), nil
	}
	return appendInt64(b, e.clrs, *(*int64)(p)), nil
}

func (e encoder) encodeUint(b []byte, p unsafe.Pointer) ([]byte, error) {
	if e.clrs == nil {
		return appendUint(b, uint64(*(*uint)(p))), nil
	}
	return appendUint64(b, e.clrs, uint64(*(*uint)(p))), nil
}

func (e encoder) encodeUintptr(b []byte, p unsafe.Pointer) ([]byte, error) {
	if e.clrs == nil {
		return appendUint(b, uint64(*(*uintptr)(p))), nil
	}
	return appendUint64(b, e.clrs, uint64(*(*uintptr)(p))), nil
}

func (e encoder) encodeUint8(b []byte, p unsafe.Pointer) ([]byte, error) {
	if e.clrs == nil {
		return appendUint(b, uint64(*(*uint8)(p))), nil
	}
	return appendUint64(b, e.clrs, uint64(*(*uint8)(p))), nil
}

func (e encoder) encodeUint16(b []byte, p unsafe.Pointer) ([]byte, error) {
	if e.clrs == nil {
		return appendUint(b, uint64(*(*uint16)(p))), nil
	}
	return appendUint64(b, e.clrs, uint64(*(*uint16)(p))), nil
}

func (e encoder) encodeUint32(b []byte, p unsafe.Pointer) ([]byte, error) {
	if e.clrs == nil {
		return appendUint(b, uint64(*(*uint32)(p))), nil
	}
	return appendUint64(b, e.clrs, uint64(*(*uint32)(p))), nil
}

func (e encoder) encodeUint64(b []byte, p unsafe.Pointer) ([]byte, error) {
	if e.clrs == nil {
		return appendUint(b, *(*uint64)(p)), nil
	}
	return appendUint64(b, e.clrs, *(*uint64)(p)), nil
}

func (e encoder) encodeFloat32(b []byte, p unsafe.Pointer) ([]byte, error) {
	if e.clrs == nil || e.clrs.Number.IsZero() {
		return e.encodeFloat(b, float64(*(*float32)(p)), 32)
	}

	b = append(b, e.clrs.Number.Prefix()...)
	var err error
	b, err = e.encodeFloat(b, float64(*(*float32)(p)), 32)
	b = appendSuffix(b, e.clrs.Number.Suffix())
	return b, err
}

func (e encoder) encodeFloat64(b []byte, p unsafe.Pointer) ([]byte, error) {
	if e.clrs == nil || e.clrs.Number.IsZero() {
		return e.encodeFloat(b, *(*float64)(p), 64)
	}

	b = append(b, e.clrs.Number.Prefix()...)
	var err error
	b, err = e.encodeFloat(b, *(*float64)(p), 64)
	b = appendSuffix(b, e.clrs.Number.Suffix())
	return b, err
}

func (e encoder) encodeFloat(b []byte, f float64, bits int) ([]byte, error) {
	switch {
	case math.IsNaN(f):
		return b, &UnsupportedValueError{Value: reflect.ValueOf(f), Str: "NaN"}
	case math.IsInf(f, 1):
		return b, &UnsupportedValueError{Value: reflect.ValueOf(f), Str: "+Inf"}
	case math.IsInf(f, -1):
		return b, &UnsupportedValueError{Value: reflect.ValueOf(f), Str: "-Inf"}
	}

	// Convert as if by ES6 number to string conversion.
	// This matches most other JSON generators.
	// See golang.org/issue/6384 and golang.org/issue/14135.
	// Like fmt %g, but the exponent cutoffs are different
	// and exponents themselves are not padded to two digits.
	abs := math.Abs(f)
	fmt := byte('f')
	// Note: Must use float32 comparisons for underlying float32 value to get precise cutoffs right.
	if abs != 0 {
		if bits == 64 && (abs < 1e-6 || abs >= 1e21) || bits == 32 && (float32(abs) < 1e-6 || float32(abs) >= 1e21) {
			fmt = 'e'
		}
	}

	b = strconv.AppendFloat(b, f, fmt, -1, bits)

	if fmt == 'e' {
		// clean up e-09 to e-9
		n := len(b)
		if n >= 4 && b[n-4] == 'e' && b[n-3] == '-' && b[n-2] == '0' {
			b[n-2] = b[n-1]
			b = b[:n-1]
		}
	}

	return b, nil
}

func (e encoder) encodeNumber(b []byte, p unsafe.Pointer) ([]byte, error) {
	n := *(*Number)(p)
	if n == "" {
		n = "0"
	}
	if err := checkNumber(n, false); err != nil {
		return b, err
	}

	if e.clrs == nil || e.clrs.Number.IsZero() {
		return append(b, n...), nil
	}

	b = append(b, e.clrs.Number.Prefix()...)
	b = append(b, n...)
	b = appendSuffix(b, e.clrs.Number.Suffix())
	return b, nil
}

// encodeQuotedNumber is encodeNumber for a Number with the "string" option,
// which encodeToString then quotes.
func (e encoder) encodeQuotedNumber(b []byte, p unsafe.Pointer) ([]byte, error) {
	if err := checkNumber(cmpOr(*(*Number)(p), "0"), true); err != nil {
		return b, err
	}
	return e.encodeNumber(b, p)
}

// checkNumber returns encoding/json's error if n is not a valid JSON number,
// which it would write quoted if quoted is set. In Go 1.27 that error is
// from Number's MarshalJSONTo method, and names what it would have written.
func checkNumber(n Number, quoted bool) error {
	if _, rest, err := parseNumber(stringToBytes(string(n))); err == nil && len(rest) == 0 {
		return nil
	}
	val := string(n)
	if quoted {
		val = `"` + val + `"`
	}
	return marshalerError(reflect.ValueOf(n), fmt.Errorf("cannot parse %q as JSON number: %w", val, strconv.ErrSyntax), "MarshalJSONTo")
}

func cmpOr(n, def Number) Number {
	if n == "" {
		return def
	}
	return n
}

// encodeKey is the encodeFunc form of appendKey, installed as the key codec
// for string-keyed maps.
func (e encoder) encodeKey(b []byte, p unsafe.Pointer) ([]byte, error) {
	return e.appendKey(b, *(*string)(p)), nil
}

// appendKey appends the object key k, colored by Palette.Key when set.
// Encoding a string cannot fail, so there is no error to return.
func (e encoder) appendKey(b []byte, k string) []byte {
	if e.clrs == nil || e.clrs.Key.IsZero() {
		e.clrs = nil
		b, _ = e.encodeString(b, unsafe.Pointer(&k))
		return b
	}

	clr := &e.clrs.Key
	b = append(b, clr.Prefix()...)
	e.clrs = nil
	b, _ = e.encodeString(b, unsafe.Pointer(&k))
	return appendSuffix(b, clr.Suffix())
}

// doEncodeString appends the string at p, quoted and escaped, with no color.
// It is encodeString with the palette masked off; callers that want a color
// other than Palette.String, such as appendKey, wrap it themselves.
func (e encoder) doEncodeString(b []byte, p unsafe.Pointer) []byte {
	e.clrs = nil
	b, _ = e.encodeString(b, p)
	return b
}

// encodeString appends the string at p, quoted and escaped, colored by
// Palette.String when set. The escape loop lives here rather than in a helper
// so that string values, the most common leaf, reach it in a single call
// from the codec; encoding a string cannot fail.
func (e encoder) encodeString(b []byte, p unsafe.Pointer) ([]byte, error) {
	s := *(*string)(p)
	escapeHTML := (e.flags & EscapeHTML) != 0

	var clr *Color // nil for no color
	if e.clrs != nil && !e.clrs.String.IsZero() {
		clr = &e.clrs.String
		b = append(b, clr.Prefix()...)
	}

	b = append(b, '"')

	i := 0
	j := 0

	// Most strings contain nothing that needs escaping. Find the first byte
	// that does, eight bytes at a time; when there is none, the whole string
	// is appended in one copy. Otherwise the scalar loop below starts at that
	// byte, with everything before it known to be clean. Strings shorter than
	// one 8-byte word gain nothing from the scan and skip it.
	if len(s) >= 8 {
		if j = escapeIndex(s, escapeHTML); j < 0 {
			b = append(b, s...)
			b = append(b, '"')
			if clr != nil {
				b = appendSuffix(b, clr.Suffix())
			}
			return b, nil
		}
	}

	for j < len(s) {
		c := s[j]

		if c >= 0x20 && c <= 0x7f && c != '\\' && c != '"' && (!escapeHTML || (c != '<' && c != '>' && c != '&')) {
			// fast path: most of the time, printable ascii characters are used
			j++
			continue
		}

		switch c {
		case '\\', '"':
			b = append(b, s[i:j]...)
			b = append(b, '\\', c)
			i = j + 1
			j = i
			continue

		case '\n':
			b = append(b, s[i:j]...)
			b = append(b, '\\', 'n')
			i = j + 1
			j = i
			continue

		case '\r':
			b = append(b, s[i:j]...)
			b = append(b, '\\', 'r')
			i = j + 1
			j = i
			continue

		case '\t':
			b = append(b, s[i:j]...)
			b = append(b, '\\', 't')
			i = j + 1
			j = i
			continue

		case '\b':
			b = append(b, s[i:j]...)
			b = append(b, '\\', 'b')
			i = j + 1
			j = i
			continue

		case '\f':
			b = append(b, s[i:j]...)
			b = append(b, '\\', 'f')
			i = j + 1
			j = i
			continue

		case '<', '>', '&':
			b = append(b, s[i:j]...)
			b = append(b, `\u00`...)
			b = append(b, hex[c>>4], hex[c&0xF])
			i = j + 1
			j = i
			continue
		}

		// This encodes bytes < 0x20 except for \t, \n and \r.
		if c < 0x20 {
			b = append(b, s[i:j]...)
			b = append(b, `\u00`...)
			b = append(b, hex[c>>4], hex[c&0xF])
			i = j + 1
			j = i
			continue
		}

		r, size := utf8.DecodeRuneInString(s[j:])

		if r == utf8.RuneError && size == 1 {
			// Invalid UTF-8 is replaced with U+FFFD, written as the raw
			// rune (not the \ufffd escape) to match encoding/json as of
			// Go 1.27, whose json/v2 backend does the same.
			b = append(b, s[i:j]...)
			b = append(b, "\ufffd"...)
			i = j + size
			j = i
			continue
		}

		switch r {
		case '\u2028', '\u2029':
			// U+2028 is LINE SEPARATOR.
			// U+2029 is PARAGRAPH SEPARATOR.
			// They are both technically valid characters in JSON strings,
			// but don't work in JSONP, which has to be evaluated as JavaScript,
			// and can lead to security holes there. It is valid JSON to
			// escape them, so we do so unconditionally.
			// See http://timelessrepo.com/json-isnt-a-javascript-subset for discussion.
			b = append(b, s[i:j]...)
			b = append(b, `\u202`...)
			b = append(b, hex[r&0xF])
			i = j + size
			j = i
			continue
		}

		j += size
	}

	b = append(b, s[i:]...)
	b = append(b, '"')
	if clr != nil {
		b = appendSuffix(b, clr.Suffix())
	}
	return b, nil
}

// encodeToString writes the value at p, encoded by encode, as a JSON string:
// the encoding is quoted and escaped, as the "string" option and integer
// map keys require. The value is encoded without color, and the quoted
// result is colored as a whole by color(e.clrs), if that is set, so that no
// color codes end up inside the string. See issue #94.
func (e encoder) encodeToString(b []byte, p unsafe.Pointer, encode encodeFunc, color func(*Palette) *Color) ([]byte, error) {
	clrs := e.clrs
	e.clrs, e.puncClrs = nil, nil

	i := len(b)
	b, err := encode(e, b, p)
	if err != nil {
		return b, err
	}

	j := len(b)
	s := b[i:]

	var clr *Color // nil for no color
	if clrs != nil && color != nil {
		if c := color(clrs); !c.IsZero() {
			clr = c
			b = append(b, clr.Prefix()...)
		}
	}
	b = e.doEncodeString(b, unsafe.Pointer(&s))
	if clr != nil {
		b = appendSuffix(b, clr.Suffix())
	}

	n := copy(b[i:], b[j:])
	return b[:i+n], nil
}

func (e encoder) encodeBytes(b []byte, p unsafe.Pointer) ([]byte, error) {
	// A nil slice renders as null, which is a null token: color it with
	// Null alone rather than nesting it inside the Bytes color. See
	// issue #67.
	if *(*[]byte)(p) == nil {
		return appendNull(b, e.clrs), nil
	}

	if e.clrs == nil || e.clrs.Bytes.IsZero() {
		return e.doEncodeBytes(b, p)
	}

	b = append(b, e.clrs.Bytes.Prefix()...)
	var err error
	b, err = e.doEncodeBytes(b, p)
	return appendSuffix(b, e.clrs.Bytes.Suffix()), err
}

func (e encoder) doEncodeBytes(b []byte, p unsafe.Pointer) ([]byte, error) {
	v := *(*[]byte)(p)
	if v == nil {
		return appendNull(b, e.clrs), nil
	}

	n := base64.StdEncoding.EncodedLen(len(v)) + 2

	if avail := cap(b) - len(b); avail < n {
		newB := make([]byte, cap(b)+(n-avail))
		copy(newB, b)
		b = newB[:len(b)]
	}

	i := len(b)
	j := len(b) + n

	b = b[:j]
	b[i] = '"'
	base64.StdEncoding.Encode(b[i+1:j-1], v)
	b[j-1] = '"'
	return b, nil
}

func (e encoder) encodeDuration(b []byte, p unsafe.Pointer) ([]byte, error) {
	// NOTE: The segmentj encoder does special handling for time.Duration (converts to string).
	//  The stdlib encoder does not. It just outputs the int64 value.
	//  We choose to follow the stdlib pattern, for fuller compatibility.

	if e.clrs == nil {
		return appendInt(b, int64(*(*time.Duration)(p))), nil
	}
	b = appendInt64(b, e.clrs, int64(*(*time.Duration)(p)))
	return b, nil

	// NOTE: if we were to follow the segmentj pattern, we'd execute the code below.
	// if e.clrs == nil {
	// 	b = append(b, '"')
	//
	// 	b = appendDuration(b, *(*time.Duration)(p))
	// 	b = append(b, '"')
	// 	return b, nil
	// }
	//
	// b = append(b, e.clrs.Time.Prefix()...)
	// b = append(b, '"')
	// b = appendDuration(b, *(*time.Duration)(p))
	// b = append(b, '"')
	// b = append(b, e.clrs.Time.Suffix()...)
	// return b, nil
}

func (e encoder) encodeTime(b []byte, p unsafe.Pointer) ([]byte, error) {
	colored := e.clrs != nil && !e.clrs.Time.IsZero()
	if colored {
		b = append(b, e.clrs.Time.Prefix()...)
	}
	b = append(b, '"')
	b, err := appendTime(b, *(*time.Time)(p))
	if err != nil {
		return b, err
	}
	b = append(b, '"')
	if colored {
		b = appendSuffix(b, e.clrs.Time.Suffix())
	}
	return b, nil
}

// appendTime appends t in RFC 3339 format, as time.Time's MarshalJSON
// does, without the quotes. As MarshalJSON does, it fails for a time
// whose year is outside 0-9999, or whose zone offset is 24 hours or more,
// which RFC 3339 can't represent. The error is encoding/json's (Go 1.27):
// a *MarshalerError for MarshalJSON on *time.Time, without the method's
// "Time.MarshalJSON: " prefix.
func appendTime(b []byte, t time.Time) ([]byte, error) {
	n := len(b)
	b = t.AppendFormat(b, time.RFC3339Nano)
	s := b[n:]
	switch {
	case s[len("9999")] != '-': // the year is 4 digits
		return b, timeMarshalerError(t, "year outside of range [0,9999]")
	case s[len(s)-1] != 'Z':
		// The offset is [+-]hh:mm, of 2-digit hours less than 24.
		if c := s[len(s)-len("Z07:00")]; '0' <= c && c <= '9' || (s[len(s)-5]-'0')*10+s[len(s)-4]-'0' >= 24 {
			return b, timeMarshalerError(t, "timezone hour outside of range [0,23]")
		}
	}
	return b, nil
}

func timeMarshalerError(t time.Time, msg string) error {
	return marshalerError(reflect.ValueOf(t), errors.New(msg), "MarshalJSON")
}

func (e encoder) encodeArray(b []byte, p unsafe.Pointer, n int, size uintptr, _ reflect.Type, encode encodeFunc) ([]byte, error) {
	if e.clrs == nil {
		if !e.indentr.enabled() {
			return e.encodeArrayPlain(b, p, n, size, encode)
		}
		return e.encodeArrayIndented(b, p, n, size, encode)
	}

	if derr := e.enter(b); derr != nil {
		return b, derr
	}
	start := len(b)
	var err error
	ind := e.indentr.enabled() // decided once per container; see encodeStruct

	b = appendPunc(b, e.puncClrs, '[')

	if n > 0 {
		if ind {
			e.indentr.depth++
		}
		for i := 0; i < n; i++ {
			if i != 0 {
				b = appendPunc(b, e.puncClrs, ',')
			}

			if ind {
				b = append(b, '\n')
				b = e.indentr.appendIndentFast(b)
			}

			if b, err = encode(e, b, unsafe.Pointer(uintptr(p)+(uintptr(i)*size))); err != nil {
				return b[:start], withIndex(err, i)
			}
		}
		if ind {
			e.indentr.depth--
			b = append(b, '\n')
			b = e.indentr.appendIndentFast(b)
		}
	}

	b = appendPunc(b, e.puncClrs, ']')

	return b, nil
}

// encodeArrayPlain is the fast path for encodeArray when no colors and no
// indenter are configured. The caller must verify both preconditions.
func (e encoder) encodeArrayPlain(b []byte, p unsafe.Pointer, n int, size uintptr, encode encodeFunc) ([]byte, error) {
	if derr := e.enter(b); derr != nil {
		return b, derr
	}
	start := len(b)
	b = append(b, '[')
	for i := 0; i < n; i++ {
		if i != 0 {
			b = append(b, ',')
		}
		var err error
		if b, err = encode(e, b, unsafe.Pointer(uintptr(p)+(uintptr(i)*size))); err != nil {
			return b[:start], withIndex(err, i)
		}
	}
	return append(b, ']'), nil
}

// encodeArrayIndented is the fast path for encodeArray when no colors are
// configured but an enabled indenter is. The caller must verify both
// preconditions.
func (e encoder) encodeArrayIndented(b []byte, p unsafe.Pointer, n int, size uintptr, encode encodeFunc) ([]byte, error) {
	if derr := e.enter(b); derr != nil {
		return b, derr
	}
	start := len(b)
	b = append(b, '[')
	if n > 0 {
		e.indentr.depth++
		for i := 0; i < n; i++ {
			if i != 0 {
				b = append(b, ',')
			}
			b = append(b, '\n')
			b = e.indentr.appendIndentFast(b)
			var err error
			if b, err = encode(e, b, unsafe.Pointer(uintptr(p)+(uintptr(i)*size))); err != nil {
				return b[:start], withIndex(err, i)
			}
		}
		e.indentr.depth--
		b = append(b, '\n')
		b = e.indentr.appendIndentFast(b)
	}
	return append(b, ']'), nil
}

func (e encoder) encodeSlice(b []byte, p unsafe.Pointer, size uintptr, t reflect.Type, encode encodeFunc) ([]byte, error) {
	s := (*slice)(p)

	if s.data == nil && s.len == 0 && s.cap == 0 {
		return appendNull(b, e.clrs), nil
	}

	if s.len == 0 && !e.indentr.enabled() {
		// As encoding/json does, an empty slice in output without
		// whitespace is written without checking the depth.
		b = appendPunc(b, e.puncClrs, '[')
		return appendPunc(b, e.puncClrs, ']'), nil
	}
	if !e.detectingCycles() {
		return e.encodeArray(b, s.data, s.len, size, t, encode)
	}
	var err error
	if b, err = e.encodeArray(b, s.data, s.len, size, t, encode); err != nil && s.len != 0 {
		v := reflect.New(t).Elem()
		*(*slice)(v.Addr().UnsafePointer()) = *s
		err = withVisit(err, v)
	}
	return b, err
}

// mapIter yields the entries of a map being encoded, in the order they are
// written, with each key's name when keys are written by name (kenc.name).
// It reads each key and value into memory of its own, made once for the
// map, rather than with reflect's MapKeys and MapIndex, which copy each key
// and value that isn't pointer-shaped to memory of its own (#100). Each
// value is read with its key, so one that may not be equal to itself, such
// as a NaN float, needs no lookup. The memory is fresh heap memory, written
// to only here: writable, so no struct in it needs to copy itself again
// (see writableCopy).
//
// Unsorted, the entries are read one at a time, into one key and one value
// that are reused, as encoding/json reuses one value for every entry, and
// each key's name is computed as it's written. Sorted (SortMapKeys), every
// entry is read first, into a slice of keys and one of values, and names
// are computed once per key for both sorting and writing, so that a
// failing method is reported before anything is written.
type mapIter struct {
	kenc mapKeyEncoding

	// key, val and name are those of the current entry.
	key, val reflect.Value
	name     string

	// sorted reports that the entries are in keys, with names, and vs, a
	// slice of their values, all in the order they were read, and that
	// perm holds their indices in the order they are written, of which i
	// is the next.
	sorted bool
	keys   []reflect.Value
	names  []string
	perm   []int
	i      int
	vs     reflect.Value
	it     reflect.MapIter
	slot   reflect.Value
	vslot  reflect.Value
}

// init readies mi for the entries of m, a map with at least one entry. An
// error is from naming a key for sorting.
func (mi *mapIter) init(e encoder, m reflect.Value, kenc mapKeyEncoding) error {
	mi.kenc = kenc
	mi.sorted = (e.flags&SortMapKeys) != 0 && (kenc.name != nil || kenc.sort != nil)
	if !mi.sorted {
		mi.it.Reset(m)
		mi.slot = reflect.New(kenc.keys.Elem()).Elem()
		mi.vslot = reflect.New(kenc.vals.Elem()).Elem()
		return nil
	}

	n := m.Len()
	ks := reflect.MakeSlice(kenc.keys, n, n)
	mi.vs = reflect.MakeSlice(kenc.vals, n, n)
	mi.keys = make([]reflect.Value, n)
	mi.perm = make([]int, n)
	mi.it.Reset(m)
	for i := 0; i < n && mi.it.Next(); i++ {
		mi.keys[i] = ks.Index(i)
		mi.keys[i].SetIterKey(&mi.it)
		mi.vs.Index(i).SetIterValue(&mi.it)
		mi.perm[i] = i
	}
	if kenc.name == nil {
		kenc.sort(mi.keys, mi.perm)
		return nil
	}
	mi.names = make([]string, n)
	for i, k := range mi.keys {
		var err error
		if mi.names[i], err = kenc.name(k); err != nil {
			return err
		}
	}
	sortByNames(mi.perm, mi.names)
	return nil
}

// next makes the next entry current, and reports whether there was one. An
// error is from naming its key.
func (mi *mapIter) next() (bool, error) {
	if mi.sorted {
		if mi.i == len(mi.perm) {
			return false, nil
		}
		j := mi.perm[mi.i]
		mi.key, mi.val = mi.keys[j], mi.vs.Index(j)
		if mi.names != nil {
			mi.name = mi.names[j]
		}
		mi.i++
		return true, nil
	}
	if !mi.it.Next() {
		return false, nil
	}
	mi.slot.SetIterKey(&mi.it)
	mi.vslot.SetIterValue(&mi.it)
	mi.key, mi.val = mi.slot, mi.vslot
	if mi.kenc.name != nil {
		var err error
		if mi.name, err = mi.kenc.name(mi.key); err != nil {
			return false, err
		}
	}
	return true, nil
}

// valuePointer returns the pointer to pass the encoder of the current
// entry's value: its address, or the value itself if it's pointer-shaped
// (see inlined).
func (mi *mapIter) valuePointer() unsafe.Pointer {
	p := mi.val.Addr().UnsafePointer()
	if mi.kenc.inlineValue {
		return *(*unsafe.Pointer)(p)
	}
	return p
}

// token returns the JSON pointer token of the current entry: its name, or
// for a string or integer key, its string or decimal form.
func (mi *mapIter) token() string {
	if mi.kenc.name != nil {
		return mi.name
	}
	return memberToken(mi.key)
}

// encodeKey writes the current entry's key: by name when the keys have
// names, else through the key codec, from the key's address.
func (mi *mapIter) encodeKey(e encoder, b []byte) ([]byte, error) {
	if mi.kenc.name != nil {
		return e.appendKey(b, mi.name), nil
	}
	return mi.kenc.encode(e, b, mi.key.Addr().UnsafePointer())
}

func (e encoder) encodeMap(b []byte, p unsafe.Pointer, t reflect.Type, kenc mapKeyEncoding, encodeValue encodeFunc) ([]byte, error) {
	if e.clrs == nil {
		return e.encodeMapFast(b, p, t, kenc, encodeValue)
	}

	m := reflect.NewAt(t, p).Elem()
	if m.IsNil() {
		return appendNull(b, e.clrs), nil
	}

	n := m.Len()
	if derr := e.enterMaybeEmpty(b, n); derr != nil {
		return b, derr
	}
	var mi mapIter
	if n != 0 {
		if err := mi.init(e, m, kenc); err != nil {
			return b, keyNameErrorAt(err, b)
		}
	}

	// Each value is read into fresh heap memory (see mapIter): writable,
	// so no struct in it needs to copy itself again. A pointer-shaped
	// value is the exception: it is passed as itself, and its encoder
	// (constructInlineValueEncodeFunc) clears the flag.
	ev := e
	ev.flags |= writableCopy

	start := len(b)
	b = appendPunc(b, e.puncClrs, '{')

	if n != 0 {
		b = e.indentr.appendByte(b, '\n')

		e.indentr.push()
		for i := 0; ; i++ {
			ok, err := mi.next()
			if err != nil {
				return b[:start], keyNameErrorAt(err, b[:start])
			}
			if !ok {
				break
			}
			if i != 0 {
				b = appendPunc(b, e.puncClrs, ',')
				b = e.indentr.appendByte(b, '\n')
			}

			b = e.indentr.appendIndent(b)
			if b, err = mi.encodeKey(e, b); err != nil {
				return b[:start], err
			}

			b = appendPunc(b, e.puncClrs, ':')
			b = e.indentr.appendByte(b, ' ')

			if b, err = encodeValue(ev, b, mi.valuePointer()); err != nil {
				return b[:start], withPath(err, mi.token())
			}
		}
		b = e.indentr.appendByte(b, '\n')
		e.indentr.pop()
		b = e.indentr.appendIndent(b)
	}

	b = appendPunc(b, e.puncClrs, '}')
	return b, nil
}

// encodeMapFast is the colorless path for encodeMap. The caller must have
// checked that e.clrs is nil; indentation is decided here once.
func (e encoder) encodeMapFast(b []byte, p unsafe.Pointer, t reflect.Type, kenc mapKeyEncoding, encodeValue encodeFunc) ([]byte, error) {
	m := reflect.NewAt(t, p).Elem()
	if m.IsNil() {
		return appendNull(b, e.clrs), nil
	}

	n := m.Len()
	if derr := e.enterMaybeEmpty(b, n); derr != nil {
		return b, derr
	}
	var mi mapIter
	if n != 0 {
		if err := mi.init(e, m, kenc); err != nil {
			return b, keyNameErrorAt(err, b)
		}
	}

	// Each value is read into fresh heap memory (see mapIter): writable,
	// so no struct in it needs to copy itself again. A pointer-shaped
	// value is the exception: it is passed as itself, and its encoder
	// (constructInlineValueEncodeFunc) clears the flag.
	ev := e
	ev.flags |= writableCopy

	ind := e.indentr.enabled()
	start := len(b)

	b = append(b, '{')
	if ind {
		e.indentr.depth++
	}

	for i := 0; n != 0; i++ {
		ok, err := mi.next()
		if err != nil {
			return b[:start], keyNameErrorAt(err, b[:start])
		}
		if !ok {
			break
		}
		if i != 0 {
			b = append(b, ',')
		}
		if ind {
			b = append(b, '\n')
			b = e.indentr.appendIndentFast(b)
		}

		if b, err = mi.encodeKey(e, b); err != nil {
			return b[:start], err
		}
		b = append(b, ':')
		if ind {
			b = append(b, ' ')
		}
		if b, err = encodeValue(ev, b, mi.valuePointer()); err != nil {
			return b[:start], withPath(err, mi.token())
		}
	}

	if ind {
		e.indentr.depth--
		if n > 0 {
			b = append(b, '\n')
			b = e.indentr.appendIndentFast(b)
		}
	}

	return append(b, '}'), nil
}

// element is one member of a map being encoded with SortMapKeys: its key
// and either its value, for map[string]interface{}, or its raw bytes, for
// map[string]RawMessage.
type element struct {
	key string
	val interface{}
	raw RawMessage
}

// mapslice collects the members of a map so that they can be sorted by key
// before encoding. It implements sort.Interface, and instances are pooled in
// mapslicePool so the sorted encodings of string-keyed maps do not allocate
// per call.
type mapslice struct {
	elements []element
}

func (m *mapslice) Len() int           { return len(m.elements) }
func (m *mapslice) Less(i, j int) bool { return m.elements[i].key < m.elements[j].key }
func (m *mapslice) Swap(i, j int)      { m.elements[i], m.elements[j] = m.elements[j], m.elements[i] }

var mapslicePool = sync.Pool{
	New: func() interface{} { return new(mapslice) },
}

// grow replaces the element buffer with one that has room for n elements.
func (m *mapslice) grow(n int) {
	m.elements = make([]element, 0, align(10, uintptr(n)))
}

// release clears the elements, so the pool holds no references, and
// returns m to the pool.
func (m *mapslice) release() {
	clear(m.elements)
	m.elements = m.elements[:0]
	mapslicePool.Put(m)
}

func (e encoder) encodeMapStringInterface(b []byte, p unsafe.Pointer) ([]byte, error) {
	if e.clrs == nil {
		return e.encodeMapStringInterfaceFast(b, p)
	}

	m := *(*map[string]interface{})(p)
	if m == nil {
		return appendNull(b, e.clrs), nil
	}

	if derr := e.enterMaybeEmpty(b, len(m)); derr != nil {
		return b, derr
	}
	start := len(b)
	ind := e.indentr.enabled() // decided once per container; see encodeStruct

	if (e.flags & SortMapKeys) == 0 {
		// Optimized code path when the program does not need the map keys to be
		// sorted.
		b = appendPunc(b, e.puncClrs, '{')

		if len(m) != 0 {
			var err error
			i := 0

			if ind {
				e.indentr.depth++
			}
			for k, v := range m {
				if i != 0 {
					b = appendPunc(b, e.puncClrs, ',')
				}

				b = e.appendColoredMember(b, ind, k)

				b, err = appendValue(b, v, e)
				if err != nil {
					return b[:start], withPath(err, k)
				}

				i++
			}
			if ind {
				e.indentr.depth--
				b = append(b, '\n')
				b = e.indentr.appendIndentFast(b)
			}
		}

		b = appendPunc(b, e.puncClrs, '}')
		return b, nil
	}

	s := mapslicePool.Get().(*mapslice) //nolint:errcheck
	if cap(s.elements) < len(m) {
		s.grow(len(m))
	}
	for key, val := range m {
		s.elements = append(s.elements, element{key: key, val: val})
	}
	sort.Sort(s)

	var err error
	b = appendPunc(b, e.puncClrs, '{')

	if len(s.elements) > 0 {
		if ind {
			e.indentr.depth++
		}
		for i := range s.elements {
			elem := s.elements[i]
			if i != 0 {
				b = appendPunc(b, e.puncClrs, ',')
			}

			b = e.appendColoredMember(b, ind, elem.key)

			b, err = appendValue(b, elem.val, e)
			if err != nil {
				err = withPath(err, elem.key)
				break
			}
		}
		if ind {
			e.indentr.depth--
			b = append(b, '\n')
			b = e.indentr.appendIndentFast(b)
		}
	}

	s.release()

	if err != nil {
		return b[:start], err
	}

	b = appendPunc(b, e.puncClrs, '}')
	return b, nil
}

// appendFastMember appends everything that precedes the i'th member's value
// in an object on the colorless path: a comma when i > 0, a newline and
// indentation when ind, the encoded key, a colon, and a space when ind.
func (e encoder) appendFastMember(b []byte, i int, ind bool, key string) []byte {
	if i != 0 {
		b = append(b, ',')
	}
	if ind {
		b = append(b, '\n')
		b = e.indentr.appendIndentFast(b)
	}
	// e.clrs is nil on this path, so encodeString writes the bare key.
	b, _ = e.encodeString(b, unsafe.Pointer(&key))
	b = append(b, ':')
	if ind {
		b = append(b, ' ')
	}
	return b
}

// appendColoredMember writes the newline and indentation (when ind is set)
// and the colored key and colon that precede a map member on the colorized
// walk. The separating comma is written by the caller.
func (e encoder) appendColoredMember(b []byte, ind bool, key string) []byte {
	if ind {
		b = append(b, '\n')
		b = e.indentr.appendIndentFast(b)
	}
	b = e.appendKey(b, key)
	b = appendPunc(b, e.puncClrs, ':')
	if ind {
		b = append(b, ' ')
	}
	return b
}

// encodeMapStringInterfaceFast is the colorless path for encodeMapStringInterface. The caller must have checked
// that e.clrs is nil; indentation is decided here once.
func (e encoder) encodeMapStringInterfaceFast(b []byte, p unsafe.Pointer) ([]byte, error) {
	m := *(*map[string]interface{})(p)
	if m == nil {
		return appendNull(b, e.clrs), nil
	}

	if derr := e.enterMaybeEmpty(b, len(m)); derr != nil {
		return b, derr
	}
	ind := e.indentr.enabled()
	start := len(b)

	b = append(b, '{')
	if ind {
		e.indentr.depth++
	}

	var err error
	n := 0

	if (e.flags & SortMapKeys) == 0 {
		for k, v := range m {
			b = e.appendFastMember(b, n, ind, k)
			if b, err = appendValue(b, v, e); err != nil {
				err = withPath(err, k)
				break
			}
			n++
		}
	} else {
		s := mapslicePool.Get().(*mapslice) //nolint:errcheck
		if cap(s.elements) < len(m) {
			s.grow(len(m))
		}
		for key, v := range m {
			s.elements = append(s.elements, element{key: key, val: v})
		}
		sort.Sort(s)

		for i := range s.elements {
			elem := s.elements[i]
			b = e.appendFastMember(b, n, ind, elem.key)
			if b, err = appendValue(b, elem.val, e); err != nil {
				err = withPath(err, elem.key)
				break
			}
			n++
		}
		s.release()
	}

	if err != nil {
		return b[:start], err
	}

	if ind {
		e.indentr.depth--
		if n > 0 {
			b = append(b, '\n')
			b = e.indentr.appendIndentFast(b)
		}
	}

	return append(b, '}'), nil
}

func (e encoder) encodeMapStringRawMessage(b []byte, p unsafe.Pointer) ([]byte, error) {
	if e.clrs == nil {
		return e.encodeMapStringRawMessageFast(b, p)
	}

	m := *(*map[string]RawMessage)(p)
	if m == nil {
		return appendNull(b, e.clrs), nil
	}

	if derr := e.enterMaybeEmpty(b, len(m)); derr != nil {
		return b, derr
	}
	start := len(b)

	if (e.flags & SortMapKeys) == 0 {
		// Optimized code path when the program does not need the map keys to be
		// sorted.
		b = appendPunc(b, e.puncClrs, '{')

		if len(m) != 0 {
			b = e.indentr.appendByte(b, '\n')

			var err error
			i := 0

			e.indentr.push()
			for k := range m {
				if i != 0 {
					b = appendPunc(b, e.puncClrs, ',')
					b = e.indentr.appendByte(b, '\n')
				}

				b = e.indentr.appendIndent(b)

				b = e.appendKey(b, k)

				b = appendPunc(b, e.puncClrs, ':')
				b = e.indentr.appendByte(b, ' ')

				v := m[k]
				b, err = e.encodeRawMessage(b, unsafe.Pointer(&v))
				if err != nil {
					break
				}

				i++
			}
			e.indentr.pop()
			if err != nil {
				return b[:start], err
			}
			b = e.indentr.appendByte(b, '\n')
			b = e.indentr.appendIndent(b)
		}

		b = appendPunc(b, e.puncClrs, '}')
		return b, nil
	}

	s := mapslicePool.Get().(*mapslice) //nolint:errcheck
	if cap(s.elements) < len(m) {
		s.grow(len(m))
	}
	for key, raw := range m {
		s.elements = append(s.elements, element{key: key, raw: raw})
	}
	sort.Sort(s)

	var err error
	b = appendPunc(b, e.puncClrs, '{')

	if len(s.elements) > 0 {
		b = e.indentr.appendByte(b, '\n')

		e.indentr.push()

		for i := range s.elements {
			if i != 0 {
				b = appendPunc(b, e.puncClrs, ',')
				b = e.indentr.appendByte(b, '\n')
			}

			b = e.indentr.appendIndent(b)

			elem := s.elements[i]
			b = e.appendKey(b, elem.key)
			b = appendPunc(b, e.puncClrs, ':')
			b = e.indentr.appendByte(b, ' ')

			b, err = e.encodeRawMessage(b, unsafe.Pointer(&elem.raw))
			if err != nil {
				break
			}
		}
		b = e.indentr.appendByte(b, '\n')
		e.indentr.pop()
		b = e.indentr.appendIndent(b)
	}

	s.release()

	if err != nil {
		return b[:start], err
	}

	b = appendPunc(b, e.puncClrs, '}')
	return b, nil
}

// encodeMapStringRawMessageFast is the colorless path for encodeMapStringRawMessage. The caller must have checked
// that e.clrs is nil; indentation is decided here once.
func (e encoder) encodeMapStringRawMessageFast(b []byte, p unsafe.Pointer) ([]byte, error) {
	m := *(*map[string]RawMessage)(p)
	if m == nil {
		return appendNull(b, e.clrs), nil
	}

	if derr := e.enterMaybeEmpty(b, len(m)); derr != nil {
		return b, derr
	}
	ind := e.indentr.enabled()
	start := len(b)

	b = append(b, '{')
	if ind {
		e.indentr.depth++
	}

	var err error
	n := 0

	if (e.flags & SortMapKeys) == 0 {
		for k, v := range m {
			b = e.appendFastMember(b, n, ind, k)
			if b, err = e.encodeRawMessage(b, unsafe.Pointer(&v)); err != nil {
				break
			}
			n++
		}
	} else {
		s := mapslicePool.Get().(*mapslice) //nolint:errcheck
		if cap(s.elements) < len(m) {
			s.grow(len(m))
		}
		for key, v := range m {
			s.elements = append(s.elements, element{key: key, raw: v})
		}
		sort.Sort(s)

		for i := range s.elements {
			elem := s.elements[i]
			b = e.appendFastMember(b, n, ind, elem.key)
			if b, err = e.encodeRawMessage(b, unsafe.Pointer(&elem.raw)); err != nil {
				break
			}
			n++
		}
		s.release()
	}

	if err != nil {
		return b[:start], err
	}

	if ind {
		e.indentr.depth--
		if n > 0 {
			b = append(b, '\n')
			b = e.indentr.appendIndentFast(b)
		}
	}

	return append(b, '}'), nil
}

func (e encoder) encodeStruct(b []byte, p unsafe.Pointer, st *structType) ([]byte, error) {
	if e.clrs == nil {
		if !e.indentr.enabled() {
			return e.encodeStructPlain(b, p, st)
		}
		return e.encodeStructIndented(b, p, st)
	}

	if derr := e.enter(b); derr != nil {
		return b, derr
	}
	var err error
	var k string
	var n int
	start := len(b)
	escapeHTML := (e.flags & EscapeHTML) != 0

	// Indentation is decided once per container, as the colorless fast
	// paths do, rather than through the nil-checked Indenter helpers on
	// every token.
	ind := e.indentr.enabled()

	b = appendPunc(b, e.puncClrs, '{')

	if ind {
		e.indentr.depth++
	}

	for i := range st.fields {
		f := &st.fields[i]
		v := unsafe.Pointer(uintptr(p) + f.offset)

		if f.flags != 0 {
			if f.flags&fieldOmitEmpty != 0 && f.empty(v) {
				continue
			}

			// A field promoted through an embedded struct pointer is omitted
			// when the pointer is nil, as encoding/json does, and is otherwise
			// encoded at its offset from the pointer's target. The nil check
			// runs before anything is written for the field, so there is
			// nothing to undo. See issues #56 and #70.
			if f.flags&fieldViaPointer != 0 {
				q := *(*unsafe.Pointer)(v)
				if q == nil {
					continue
				}
				v = unsafe.Pointer(uintptr(q) + f.ptrOffset)
			}
		}

		if n != 0 {
			b = appendPunc(b, e.puncClrs, ',')
		}

		if escapeHTML {
			k = f.html
		} else {
			k = f.json
		}

		if ind {
			b = append(b, '\n')
			b = e.indentr.appendIndentFast(b)
		}

		if e.clrs.Key.IsZero() {
			b = append(b, k...)
		} else {
			b = append(b, e.clrs.Key.Prefix()...)
			b = append(b, k...)
			b = appendSuffix(b, e.clrs.Key.Suffix())
		}

		b = appendPunc(b, e.puncClrs, ':')

		if ind {
			b = append(b, ' ')
		}

		if b, err = f.codec.encode(e, b, v); err != nil {
			return b[:start], withPath(err, f.name)
		}

		n++
	}

	if st.fallback != nil {
		if b, n, err = e.appendFallbackMembers(b, p, st.fallback, n, ind); err != nil {
			return b[:start], err
		}
	}

	if ind {
		e.indentr.depth--
		if n > 0 {
			b = append(b, '\n')
			b = e.indentr.appendIndentFast(b)
		}
	}

	b = appendPunc(b, e.puncClrs, '}')
	return b, nil
}

func (e encoder) encodeStructPlain(b []byte, p unsafe.Pointer, st *structType) ([]byte, error) {
	if derr := e.enter(b); derr != nil {
		return b, derr
	}
	var k string
	var n int
	start := len(b)
	escapeHTML := (e.flags & EscapeHTML) != 0

	b = append(b, '{')

	for i := range st.fields {
		f := &st.fields[i]
		v := unsafe.Pointer(uintptr(p) + f.offset)

		if f.flags != 0 {
			if f.flags&fieldOmitEmpty != 0 && f.empty(v) {
				continue
			}

			// Promoted through an embedded struct pointer; see encodeStruct.
			if f.flags&fieldViaPointer != 0 {
				q := *(*unsafe.Pointer)(v)
				if q == nil {
					continue
				}
				v = unsafe.Pointer(uintptr(q) + f.ptrOffset)
			}
		}

		if escapeHTML {
			k = f.keyPlainHTML
		} else {
			k = f.keyPlain
		}

		// k carries the separating comma; the first member drops it.
		if n != 0 {
			b = append(b, k...)
		} else {
			b = append(b, k[1:]...)
		}

		var err error
		if b, err = f.codec.encode(e, b, v); err != nil {
			return b[:start], withPath(err, f.name)
		}

		n++
	}

	if st.fallback != nil {
		var err error
		if b, _, err = e.appendFallbackMembers(b, p, st.fallback, n, false); err != nil {
			return b[:start], err
		}
	}

	return append(b, '}'), nil
}

func (e encoder) encodeStructIndented(b []byte, p unsafe.Pointer, st *structType) ([]byte, error) {
	if derr := e.enter(b); derr != nil {
		return b, derr
	}
	var k string
	var n int
	start := len(b)
	escapeHTML := (e.flags & EscapeHTML) != 0

	b = append(b, '{')

	e.indentr.depth++

	for i := range st.fields {
		f := &st.fields[i]
		v := unsafe.Pointer(uintptr(p) + f.offset)

		if f.flags != 0 {
			if f.flags&fieldOmitEmpty != 0 && f.empty(v) {
				continue
			}

			// Promoted through an embedded struct pointer; see encodeStruct.
			if f.flags&fieldViaPointer != 0 {
				q := *(*unsafe.Pointer)(v)
				if q == nil {
					continue
				}
				v = unsafe.Pointer(uintptr(q) + f.ptrOffset)
			}
		}

		if n != 0 {
			b = append(b, ',')
		}

		b = append(b, '\n')

		if escapeHTML {
			k = f.keyIndentHTML
		} else {
			k = f.keyIndent
		}

		b = e.indentr.appendIndentFast(b)
		b = append(b, k...)

		var err error
		if b, err = f.codec.encode(e, b, v); err != nil {
			return b[:start], withPath(err, f.name)
		}

		n++
	}

	if st.fallback != nil {
		var err error
		if b, n, err = e.appendFallbackMembers(b, p, st.fallback, n, true); err != nil {
			return b[:start], err
		}
	}

	e.indentr.depth--

	if n > 0 {
		b = append(b, '\n')
		b = e.indentr.appendIndentFast(b)
	}

	return append(b, '}'), nil
}

// encodeEmbeddedStructPointer encodes a field promoted through the second or
// deeper level of a chain of embedded struct pointers: p addresses an inner
// pointer word, which is dereferenced here. The outermost pointer is handled
// by the struct encoders (see fieldViaPointer), and a nil inner
// pointer is caught by the field's synthesized omitempty check before the
// codec is called, so p is non-nil here in practice. Should a nil pointer
// arrive anyway, it encodes as null, which keeps the output well-formed.
func (e encoder) encodeEmbeddedStructPointer(b []byte, p unsafe.Pointer, _ reflect.Type, _ bool, offset uintptr, encode encodeFunc) ([]byte, error) {
	p = *(*unsafe.Pointer)(p)
	if p == nil {
		return appendNull(b, e.clrs), nil
	}
	return encode(e, b, unsafe.Pointer(uintptr(p)+offset))
}

// encodePointer encodes the pointer of type t at p, whose target encode
// encodes.
//
// It counts the pointers followed in a row at any depth, not only past
// startDetectingCyclesAfter as encoding/json does, so that a cycle through
// pointers and interfaces alone, which opens no containers, fails rather than
// overflowing the stack (see hop). Below that depth, the pointers are
// recorded only for that error, so that other errors, and the cycles
// encoding/json reports, are as in encoding/json.
func (e encoder) encodePointer(b []byte, p unsafe.Pointer, t reflect.Type, encode encodeFunc) ([]byte, error) {
	if q := *(*unsafe.Pointer)(p); q != nil {
		err := e.hop()
		if err == nil {
			b, err = encode(e, b, q)
		}
		if err != nil && (e.detectingCycles() || isPointerChainError(err)) {
			err = withVisit(err, visitedPointer(t, q))
		}
		return b, err
	}
	return e.encodeNull(b, nil)
}

func (e encoder) encodeInterface(b []byte, p unsafe.Pointer) ([]byte, error) {
	return appendValue(b, *(*interface{})(p), e)
}

func (e encoder) encodeMaybeEmptyInterface(b []byte, p unsafe.Pointer, t reflect.Type) ([]byte, error) {
	return appendValue(b, reflect.NewAt(t, p).Elem().Interface(), e)
}

func (e encoder) encodeUnsupportedTypeError(b []byte, _ unsafe.Pointer, t reflect.Type) ([]byte, error) {
	return b, &UnsupportedTypeError{Type: t}
}

// encodeRawMessage encodes a RawMessage to b, applying colorization and
// indentation as configured on the encoder.
//
// The message is re-encoded by walking its JSON tokens on the fly (via
// [Tokenizer]) and emitting them in source order. This is important for two
// reasons: it preserves the original ordering of object keys (an earlier
// implementation round-tripped the message through a map[string]interface{},
// which reordered keys nondeterministically; see issue #19), and it allows the
// individual tokens (keys, strings, numbers, etc.) to be colorized.
//
// When TrustRawMessage is set the message bytes are emitted without an upfront
// validity check. If such a message turns out to be malformed and cannot be
// tokenized, encodeRawMessage honors the "trust" contract by emitting the raw
// bytes verbatim (uncolorized) rather than returning an error.
func (e encoder) encodeRawMessage(b []byte, p unsafe.Pointer) ([]byte, error) {
	v := *(*RawMessage)(p)

	if v == nil {
		return appendNull(b, e.clrs), nil
	}

	if (e.flags & TrustRawMessage) != 0 {
		return e.appendTrustedRaw(b, v)
	}

	// encoding/json encodes a RawMessage through its MarshalJSON method,
	// so it is checked as that method's output is. The message as a
	// reflect.Value, for an error, is made in place: boxing it, as
	// reflect.ValueOf does, would allocate for every message.
	s, err := e.parseMarshaled(b, v, reflect.NewAt(rawMessageType, p).Elem())
	if err != nil {
		return b, err
	}
	if spareOverlaps(b, s) {
		// The message is in b's spare capacity, as when the caller appends
		// to the buffer that holds it: writing would overwrite what is
		// still to be read, as soon as the output grows past the input.
		s = bytes.Clone(s)
	}
	return e.appendRawMessageTokens(b, s)
}

// appendTrustedRaw appends s, a RawMessage or MarshalJSON output trusted
// with TrustRawMessage, without checking it first: null if s is nil, and
// otherwise re-encoded, or, if it can't be tokenized, written verbatim, as
// the TrustRawMessage contract says.
func (e encoder) appendTrustedRaw(b, s []byte) ([]byte, error) {
	if s == nil {
		return appendNull(b, e.clrs), nil
	}
	if spareOverlaps(b, s) {
		// As in encodeRawMessage: writing would overwrite s.
		s = bytes.Clone(s)
	}
	b, err := e.appendRawMessageTokens(b, s)
	if err != nil {
		// Not well-formed JSON: emit the bytes without validation or
		// colorization, escaped as appendRawMessageVerbatim describes.
		return e.appendRawMessageVerbatim(b, s)
	}
	return b, nil
}

// appendRawMessageVerbatim appends a (possibly malformed) trusted RawMessage to
// b without colorization. With EscapeHTML, it is compacted and <, > and & in
// what look like its strings are escaped, as before. U+2028 and U+2029 are
// then escaped wherever they are, since s can't be parsed to find its
// strings. With an indenter, it is indented as well as it can be.
func (e encoder) appendRawMessageVerbatim(b, s []byte) ([]byte, error) {
	if (e.flags & EscapeHTML) != 0 {
		s = appendCompactEscapeHTML(nil, s)
	}

	if !e.indentr.enabled() {
		return appendEscapeLineTerminators(b, s), nil
	}

	if bytes.IndexByte(s, 0xE2) >= 0 {
		s = appendEscapeLineTerminators(nil, s)
	}

	// Indent reproduces the standard library's indentation. The "prefix" arg is
	// the current indentation. If s is malformed, Indent fails; fall back to
	// appending the bytes unchanged.
	pre := e.indentr.appendIndent(nil)
	buf := &bytes.Buffer{}
	if err := Indent(buf, s, string(pre), e.indentr.indent); err != nil {
		return append(b, s...), nil //nolint:nilerr
	}

	return append(b, buf.Bytes()...), nil
}

// rawFrame tracks the state of one open container (object or array) while
// re-encoding a RawMessage. count is the number of elements (object members or
// array elements) emitted so far in this container.
type rawFrame struct {
	isObject bool
	count    int
}

// tokenizerPool holds the Tokenizers appendRawMessageTokens reads with: one
// for each call, for every MarshalJSON output and RawMessage, would be on
// the heap, since a Tokenizer's stack is in its own memory, which escape
// analysis takes as the Tokenizer escaping (#99).
var tokenizerPool = sync.Pool{New: func() any { return new(Tokenizer) }}

// appendRawMessageTokens re-encodes the JSON in s, appending the result to b.
// It preserves the source ordering of object keys while applying the
// encoder's colorization and indentation. The output is byte-for-byte
// deterministic for a given input.
//
// The layout (placement of newlines, indentation, commas, and the space after
// a colon) mirrors that produced by encodeMap and encodeArray, so that a
// RawMessage is rendered identically to an equivalent natively-encoded value.
func (e encoder) appendRawMessageTokens(b, s []byte) ([]byte, error) {
	start := len(b)

	// A malformed message can end with container frames still pushed.
	// Record the depth so the error return can restore it: when the
	// message is trusted, encodeRawMessage swallows the error and emits the
	// bytes verbatim, so the reset-on-error in Append never runs.
	// See issue #66.
	var depth int
	if e.indentr != nil {
		depth = e.indentr.depth
	}

	stack := make([]rawFrame, 0, 8)

	// U+2028 and U+2029 start with 0xE2, which most messages don't hold:
	// one scan of the message spares checking each string for them.
	lineTerms := bytes.IndexByte(s, 0xE2) >= 0

	tok, _ := tokenizerPool.Get().(*Tokenizer)
	tok.Reset(s)
	defer func() {
		tok.Reset(nil) // not to keep s
		tokenizerPool.Put(tok)
	}()
	for tok.Next() {
		d := tok.Delim

		switch d {
		case ':':
			b = appendPunc(b, e.puncClrs, ':')
			b = e.indentr.appendByte(b, ' ')
			continue
		case ',':
			// Element separators are emitted as part of the prefix of the
			// element that follows; nothing to do here.
			continue
		case '}', ']':
			// Close the current container. If it had any elements, the closing
			// delimiter goes on its own line at the parent's indentation.
			top := len(stack) - 1
			had := top >= 0 && stack[top].count > 0
			if top >= 0 {
				stack = stack[:top]
			}
			e.indentr.pop()
			if had {
				b = e.indentr.appendByte(b, '\n')
				b = e.indentr.appendIndent(b)
			}
			b = appendPunc(b, e.puncClrs, tok.Value[0])
			continue
		}

		// At this point the token starts a value: either a scalar
		// (string/number/bool/null), an object key, or an opening delimiter.
		// Emit the leading comma/newline/indentation if it begins a new line
		// (an object key or an array element), then the token itself.
		isKey := d == 0 && tok.IsKey
		b = e.appendRawMessageItemPrefix(b, stack, isKey)

		switch d {
		case '{', '[':
			b = appendPunc(b, e.puncClrs, tok.Value[0])
			e.indentr.push()
			stack = append(stack, rawFrame{isObject: d == '{'})
		default:
			b = e.appendRawMessageScalar(b, tok.Value, isKey, lineTerms)
		}
	}

	err := tok.Err
	if err == nil && len(stack) > 0 {
		// Input ended inside a container. The tokenizer reports no error
		// for that, but the message is malformed all the same.
		err = unexpectedEOF(s[len(s):])
	}

	if err != nil {
		if e.indentr != nil {
			e.indentr.depth = depth
		}
		return b[:start], err
	}

	return b, nil
}

// appendRawMessageItemPrefix emits the punctuation and whitespace that precede
// an item that begins a new line: object keys and array elements. Object
// member values (which follow a colon) and the top-level value are emitted
// inline, so they receive no prefix. The first item in a container is preceded
// by a newline+indent; subsequent items are additionally separated from the
// previous item by a comma.
func (e encoder) appendRawMessageItemPrefix(b []byte, stack []rawFrame, isKey bool) []byte {
	top := len(stack) - 1
	if top < 0 {
		// Top-level value; no surrounding container.
		return b
	}

	frame := &stack[top]
	if frame.isObject && !isKey {
		// An object member value: emitted inline after the colon.
		return b
	}

	if frame.count > 0 {
		b = appendPunc(b, e.puncClrs, ',')
	}
	frame.count++

	b = e.indentr.appendByte(b, '\n')
	b = e.indentr.appendIndent(b)
	return b
}

// appendRawMessageScalar appends a single colorized scalar token to b. The
// token bytes v are the raw JSON representation (e.g. a quoted string,
// number, true/false, or null). isKey reports whether the token is an object
// key, which is colorized using the Key color rather than the value colors.
// lineTerms reports that the message may hold U+2028 or U+2029, which a
// string is then checked for.
func (e encoder) appendRawMessageScalar(b []byte, v RawValue, isKey, lineTerms bool) []byte {
	escapeHTML := (e.flags & EscapeHTML) != 0

	var clr *Color
	if e.clrs != nil {
		switch {
		case isKey:
			clr = &e.clrs.Key
		case v.String():
			clr = &e.clrs.String
		case v.Number():
			clr = &e.clrs.Number
		case v.True(), v.False():
			clr = &e.clrs.Bool
		case v.Null():
			clr = &e.clrs.Null
		}
	}

	if clr == nil || clr.IsZero() {
		if v.String() && (escapeHTML || lineTerms) {
			return appendStringToken(b, v, escapeHTML)
		}
		return append(b, v...)
	}

	b = append(b, clr.Prefix()...)
	if v.String() && (escapeHTML || lineTerms) {
		b = appendStringToken(b, v, escapeHTML)
	} else {
		b = append(b, v...)
	}
	return appendSuffix(b, clr.Suffix())
}

// spareOverlaps reports whether s lies, at least in part, in the spare
// capacity of b, b[len(b):cap(b)], which appending to b writes to.
func spareOverlaps(b, s []byte) bool {
	n := cap(b) - len(b)
	if n == 0 || len(s) == 0 {
		return false
	}
	spare := uintptr(unsafe.Pointer(unsafe.SliceData(b))) + uintptr(len(b))
	start := uintptr(unsafe.Pointer(unsafe.SliceData(s)))
	return start < spare+uintptr(n) && spare < start+uintptr(len(s))
}

// appendStringToken appends s, a valid JSON string, quotes included, from
// a RawMessage or a MarshalJSON method's output. As in Go 1.27's
// encoding/json, U+2028 and U+2029 are always escaped, and <, > and & are
// escaped if html is set; the rest is kept as it is, escapes included.
func appendStringToken(b, s []byte, html bool) []byte {
	if html {
		return appendCompactEscapeHTML(b, s)
	}
	return appendEscapeLineTerminators(b, s)
}

// appendEscapeLineTerminators appends src to dst with each U+2028 and
// U+2029 written as \u2028 and \u2029. They are valid in a JSON string, but
// end a line in JavaScript before ES2019, so encoding/json escapes them.
func appendEscapeLineTerminators(dst, src []byte) []byte {
	for {
		i := bytes.IndexByte(src, 0xE2)
		if i < 0 {
			return append(dst, src...)
		}
		// U+2028 and U+2029 are E2 80 A8 and E2 80 A9.
		if i+2 < len(src) && src[i+1] == 0x80 && src[i+2]&^1 == 0xA8 {
			dst = append(dst, src[:i]...)
			dst = append(dst, `\u202`...)
			dst = append(dst, hex[src[i+2]&0xF])
			src = src[i+3:]
			continue
		}
		dst = append(dst, src[:i+1]...)
		src = src[i+1:]
	}
}

// encodeJSONMarshaler suffers from the same defect as encodeRawMessage; it
// can result in keys being reordered.
func (e encoder) encodeJSONMarshaler(b []byte, p unsafe.Pointer, t reflect.Type, pointer bool) ([]byte, error) {
	v := reflect.NewAt(t, p)

	if !pointer {
		v = v.Elem()
	}

	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return appendNull(b, e.clrs), nil
		}
	}

	m := methodOf[Marshaler](v, p, t, pointer)
	j, err := m.MarshalJSON()
	if err != nil {
		return b, marshalerError(v, err, "MarshalJSON")
	}

	if e.flags&TrustRawMessage != 0 {
		// The output is trusted like a RawMessage: written as given, without
		// validation, as before TrustRawMessage was extended to it. Written
		// directly, not as a RawMessage through appendValue, which would
		// box it in an interface (#99).
		return e.appendTrustedRaw(b, j)
	}

	s, err := e.parseMarshaled(b, j, v)
	if err != nil {
		return b, err
	}
	if spareOverlaps(b, s) {
		// As in encodeRawMessage: writing would overwrite s.
		s = bytes.Clone(s)
	}
	return e.appendRawMessageTokens(b, s)
}

// parseMarshaled returns the JSON value in j, the output of v's MarshalJSON
// method or the RawMessage v, checked as encoding/json checks it: j must be
// exactly one JSON value, with optional surrounding whitespace, and nest no
// deeper than maxDepth. The value is then rewritten compactly (and
// indented and colored like any other value). b is the output before it.
func (e encoder) parseMarshaled(b, j []byte, v reflect.Value) ([]byte, error) {
	// The depth is checked first, by a loop: parseValue recurses once per
	// level, so output nested millions deep would overflow the stack.
	if err := e.rawDepthError(b, j, v, "MarshalJSON", false); err != nil {
		return nil, e.firstMarshaledError(b, j, v, err)
	}
	s, rest, perr := parseValue(trimJSONSpace(j))
	if perr != nil || len(rest) != 0 {
		// Report the syntax error as Go 1.27's default encoding/json does,
		// in its wording, wrapped in a *MarshalerError (see compactError).
		// This runs only for invalid output.
		// Trailing bytes are not whitespace, so the standard library rejects
		// them too; only a stricter parseValue can leave serr nil.
		serr := compactError(j)
		if serr == nil {
			serr = perr
		}
		// Invalid output can be too deep even though it is short, which
		// rawDepthError assumed above; encoding/json reports whichever
		// error comes first.
		if derr := e.rawDepthError(b, j, v, "MarshalJSON", true); derr != nil {
			return nil, e.firstMarshaledError(b, j, v, derr)
		}
		return nil, methodSyntaxError(b, serr, v)
	}
	return s, nil
}

// firstMarshaledError returns derr, the depth error for the output j of v's
// MarshalJSON method, or RawMessage v, written after b, unless j has a
// syntax error first, which encoding/json, reading j in order, reports
// instead. That includes a byte that is invalid where it is, but that
// rawDepthError, which only counts brackets, took to open a value too deep.
func (e encoder) firstMarshaledError(b, j []byte, v reflect.Value, derr error) error {
	if _, ok := derr.(*depthError); !ok { //nolint:errorlint // internal type, never wrapped
		return derr
	}
	if serr := scanJSON(j, maxDepth-e.depth()); serr != nil && !serr.depth {
		return methodSyntaxError(b, serr.syntaxError(), v)
	}
	return derr
}

// encodeJSONMarshalerTo encodes a value through its json/v2 MarshalJSONTo
// method, which encoding/json in Go 1.27 prefers to every other method. The
// standard library calls the method, through an Encoder with this encoder's
// HTML escaping and the field's string option, so a method that reads
// those options sees what encoding/json would pass it. Its output is
// written like a RawMessage, and errors are reported by the standard library.
//
// The method runs in a standalone encoding, not within the enclosing
// document, so jsontext.Encoder state that depends on position, such as
// StackPointer, is that of a top-level value (#90).
func (e encoder) encodeJSONMarshalerTo(b []byte, p unsafe.Pointer, t reflect.Type, pointer, canAddr, stringTag bool) ([]byte, error) {
	v := reflect.NewAt(t, p)

	if !pointer {
		v = v.Elem()
	}

	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return appendNull(b, e.clrs), nil
		}
	}

	x := marshalerToValue(v, p, t, pointer, canAddr)
	if t.Kind() == reflect.Interface {
		// Pass the interface itself, by pointer, so that the standard
		// library applies its rule for a marshaler interface holding a nil
		// pointer: it calls the method on the nil pointer.
		x = reflect.NewAt(t, p).Interface()
	}

	// The method's output is compact. Indentation and colors are applied
	// below, so even a prefix or indent with non-whitespace is supported.
	html := e.flags&EscapeHTML != 0
	me := getMarshalerToEncoder(html)
	defer putMarshalerToEncoder(me)
	var err error
	if stringTag {
		err = marshalStringTaggedTo(&me.buf, x, html, 0)
	} else {
		err = me.enc.Encode(x)
	}
	if err != nil {
		// Output too deep on its own fails standalone, at its offset from
		// the top level; encoding/json reports it in place, past the
		// output before it, and sooner by the depth around it.
		var se *SyntaxError
		if e.depth() > 0 && errors.As(err, &se) && se != nil && se.Error() == maxDepthMessage {
			de := &depthError{out: append([]byte(nil), b...), extra: int(se.Offset), v: v, method: "MarshalJSONTo"}
			return b, e.marshalerToDepthOffset(de, x, stringTag)
		}
		return b, err
	}
	out := bytes.TrimSuffix(me.buf.Bytes(), []byte{'\n'})
	if err := e.rawDepthError(b, out, v, "MarshalJSONTo", false); err != nil {
		return b, e.marshalerToDepthOffset(err, x, stringTag)
	}
	return e.appendRawMessageTokens(b, out)
}

// marshalerToEncoder is an encoding/json Encoder writing to its own buffer,
// with which encodeJSONMarshalerTo has the standard library call a
// MarshalJSONTo method. They are pooled, one pool for each HTML escaping
// setting, rather than made for each call, with the options SetEscapeHTML
// joins and the buffer's growth (#162). It is encoding/json's own Encoder,
// so that the method gets exactly the encoder it gets from Encode.
type marshalerToEncoder struct {
	buf  bytes.Buffer
	enc  *stdjson.Encoder
	html bool // HTML escaping, as for its pool
}

// marshalerToEncoders holds marshalerToEncoders without and with HTML
// escaping.
var marshalerToEncoders = [2]sync.Pool{
	{New: func() any { return newMarshalerToEncoder(false) }},
	{New: func() any { return newMarshalerToEncoder(true) }},
}

func newMarshalerToEncoder(escapeHTML bool) *marshalerToEncoder {
	me := &marshalerToEncoder{html: escapeHTML}
	me.enc = stdjson.NewEncoder(&me.buf)
	me.enc.SetEscapeHTML(escapeHTML)
	return me
}

// getMarshalerToEncoder returns a marshalerToEncoder, with HTML escaping if
// escapeHTML is set, and an empty buffer.
func getMarshalerToEncoder(escapeHTML bool) *marshalerToEncoder {
	i := 0
	if escapeHTML {
		i = 1
	}
	me, _ := marshalerToEncoders[i].Get().(*marshalerToEncoder)
	me.buf.Reset()
	return me
}

// putMarshalerToEncoder puts me back in its pool, unless its buffer has
// grown large, which the pool would keep alive.
func putMarshalerToEncoder(me *marshalerToEncoder) {
	if me.buf.Cap() > 64<<10 {
		return
	}
	i := 0
	if me.html {
		i = 1
	}
	me.buf.Reset()
	marshalerToEncoders[i].Put(me)
}

// trimJSONSpace trims JSON whitespace from both ends of b.
func trimJSONSpace(b []byte) []byte {
	isSpace := func(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }
	for len(b) > 0 && isSpace(b[0]) {
		b = b[1:]
	}
	for len(b) > 0 && isSpace(b[len(b)-1]) {
		b = b[:len(b)-1]
	}
	return b
}

func (e encoder) encodeTextMarshaler(b []byte, p unsafe.Pointer, t reflect.Type, pointer bool) ([]byte, error) {
	v := reflect.NewAt(t, p)

	if !pointer {
		v = v.Elem()
	}

	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return appendNull(b, e.clrs), nil
		}
	}

	tm := methodOf[encoding.TextMarshaler](v, p, t, pointer)
	s, err := tm.MarshalText()
	if err != nil {
		return b, marshalerError(v, err, "MarshalText")
	}

	return e.appendMarshaledText(b, s), nil
}

func (e encoder) encodeTextAppender(b []byte, p unsafe.Pointer, t reflect.Type, pointer bool) ([]byte, error) {
	v := reflect.NewAt(t, p)

	if !pointer {
		v = v.Elem()
	}

	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return appendNull(b, e.clrs), nil
		}
	}

	ta := methodOf[encoding.TextAppender](v, p, t, pointer)
	s, err := ta.AppendText(nil)
	if err != nil {
		return b, marshalerError(v, err, "AppendText")
	}

	return e.appendMarshaledText(b, s), nil
}

// methodOf returns the value of type t at p, whose reflect.Value is v, as I,
// an interface of one of t's marshaling methods, to call it with. For a
// value whose method has a value receiver (pointer not set), that's a *T
// pointing to the value, whose method set holds T's value methods. Boxing
// the value itself, as v.Interface() does, would copy it to memory of its
// own on every call, where a pointer is held in the interface as it is;
// the method then gets a copy of its receiver, as it would anyway (#99).
//
// A pointer or interface type is held in an interface as it is already,
// and so is boxed. So is a type whose *T lacks the method: a struct made
// by reflect.StructOf can have a method promoted from an embedded field
// that its pointer doesn't.
func methodOf[I any](v reflect.Value, p unsafe.Pointer, t reflect.Type, pointer bool) I {
	if !pointer && t.Kind() != reflect.Pointer && t.Kind() != reflect.Interface {
		if m, ok := reflect.NewAt(t, p).Interface().(I); ok {
			return m
		}
	}
	m, _ := v.Interface().(I)
	return m
}

// appendMarshaledText appends text produced by MarshalText or AppendText as a
// JSON string, colored by the TextMarshaler color when one is set.
func (e encoder) appendMarshaledText(b, s []byte) []byte {
	if e.clrs == nil {
		return e.doEncodeString(b, unsafe.Pointer(&s))
	}

	clr := textMarshalerColor(e.clrs)
	if clr.IsZero() {
		return e.doEncodeString(b, unsafe.Pointer(&s))
	}

	b = append(b, clr.Prefix()...)
	b = e.doEncodeString(b, unsafe.Pointer(&s))
	return appendSuffix(b, clr.Suffix())
}

// marshalerError wraps err, returned by (or about the output of) the
// marshaling method named sourceFunc on v, as encoding/json does: in a
// *MarshalerError whose Type is the pointer type the method was called
// through, so the message reads "json: error calling <sourceFunc> for type
// *T: ...".
func marshalerError(v reflect.Value, err error, sourceFunc string) error {
	if v.Kind() == reflect.Interface && !v.IsNil() {
		v = v.Elem()
	}
	t := v.Type()
	if t.Kind() != reflect.Pointer {
		t = reflect.PointerTo(t)
	}
	if errors.Is(err, errors.ErrUnsupported) {
		// Go 1.27's encoding/json reserves errors.ErrUnsupported (for
		// json/v2's methods, to fall back to the default encoding), and so
		// replaces it from MarshalJSON, MarshalText and AppendText.
		err = errors.New(sourceFunc + " method may not return errors.ErrUnsupported")
	}
	me := &MarshalerError{Type: t, Err: legacyMarshalMethodError(err)}
	setMarshalerErrorSource(me, sourceFunc)
	return me
}

// setMarshalerErrorSource sets the method name that MarshalerError.Error
// reports. The field is unexported and the standard library has no
// constructor for it, so it is set by name through reflect; if a future Go
// release renames it, the message falls back to the standard library's
// default ("MarshalJSON") rather than failing.
func setMarshalerErrorSource(me *MarshalerError, sourceFunc string) {
	f := reflect.ValueOf(me).Elem().FieldByName("sourceFunc")
	if !f.IsValid() || f.Kind() != reflect.String {
		return
	}
	reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().SetString(sourceFunc)
}

func appendCompactEscapeHTML(dst, src []byte) []byte {
	start := 0
	escape := false
	inString := false

	for i, c := range src {
		if !inString {
			switch c {
			case '"': // enter string
				inString = true
			case ' ', '\n', '\r', '\t': // skip space
				if start < i {
					dst = append(dst, src[start:i]...)
				}
				start = i + 1
			}
			continue
		}

		if escape {
			escape = false
			continue
		}

		if c == '\\' {
			escape = true
			continue
		}

		if c == '"' {
			inString = false
			continue
		}

		if c == '<' || c == '>' || c == '&' {
			if start < i {
				dst = append(dst, src[start:i]...)
			}
			dst = append(dst, `\u00`...)
			dst = append(dst, hex[c>>4], hex[c&0xF])
			start = i + 1
			continue
		}

		// Convert U+2028 and U+2029 (E2 80 A8 and E2 80 A9).
		if c == 0xE2 && i+2 < len(src) && src[i+1] == 0x80 && src[i+2]&^1 == 0xA8 {
			if start < i {
				dst = append(dst, src[start:i]...)
			}
			dst = append(dst, `\u202`...)
			dst = append(dst, hex[src[i+2]&0xF])
			start = i + 3
			continue
		}
	}

	if start < len(src) {
		dst = append(dst, src[start:]...)
	}

	return dst
}

// Indenter is used to indent JSON, controlling the prefix and indent
// strings applied at each nesting level. Construct an Indenter with
// [NewIndenter], and pass it (or nil for no indentation) to [Append].
//
// A nil *Indenter is valid and disables indentation, producing compact
// output. All Indenter methods are safe to use with a nil receiver.
type Indenter struct {
	disabled bool
	prefix   string
	indent   string
	depth    int
}

// NewIndenter returns a new Indenter instance for use with [Append]. The
// prefix is prepended to each indented line, and indent is repeated once
// per nesting level, matching the semantics of [Encoder.SetIndent] and
// [encoding/json.Encoder.SetIndent]. If prefix and indent are both empty,
// the Indenter is effectively disabled, and the resulting JSON is compact
// (equivalent to passing a nil *Indenter to Append).
func NewIndenter(prefix, indent string) *Indenter {
	return &Indenter{
		disabled: prefix == "" && indent == "",
		prefix:   prefix,
		indent:   indent,
	}
}

// enabled reports whether in produces indentation: a nil *Indenter and an
// Indenter constructed with an empty prefix and indent are both disabled.
// Every dispatcher that routes into an *Indented fast path, and every
// caller of appendIndentFast, relies on this single definition.
func (in *Indenter) enabled() bool {
	return in != nil && !in.disabled
}

// push increases the indentation level.
func (in *Indenter) push() {
	if in != nil {
		in.depth++
	}
}

// pop decreases the indentation level.
func (in *Indenter) pop() {
	if in != nil {
		in.depth--
	}
}

// appendByte appends a to b if the Indenter is non-nil and enabled.
// Otherwise b is returned unmodified.
func (in *Indenter) appendByte(b []byte, a byte) []byte {
	if !in.enabled() {
		return b
	}

	return append(b, a)
}

// appendIndent writes indentation to b, returning the resulting slice.
// If the Indenter is nil or disabled b is returned unchanged.
func (in *Indenter) appendIndent(b []byte) []byte {
	if !in.enabled() {
		return b
	}

	return in.appendIndentFast(b)
}

// appendIndentFast writes indentation to b without any nil or disabled
// check. Callers must only reach it when in.enabled(); the colorless fast
// paths verify that once per container, then call this directly to skip
// the per-token check.
func (in *Indenter) appendIndentFast(b []byte) []byte {
	b = append(b, in.prefix...)
	for i := 0; i < in.depth; i++ {
		b = append(b, in.indent...)
	}
	return b
}
