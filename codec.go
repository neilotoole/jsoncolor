package jsoncolor

import (
	"cmp"
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"
	"unsafe"
)

// codec is the pair of functions that encode and decode values of one Go
// type. constructCodec builds one per type, composing the codecs of element,
// key and field types, and the type-to-codec cache (see cacheLoad and
// cacheStore) memoizes the result, so the reflect work happens once per type
// rather than once per value.
type codec struct {
	encode encodeFunc
	decode decodeFunc

	// decodeNext, for a type whose pointer has json/v2's
	// UnmarshalJSONFrom, decodes the value as decode would without that
	// method, as when the method declines (see decodeJSONUnmarshalerFrom).
	decodeNext decodeFunc

	// from, for a cached codec, records how decoding its type can reach
	// an UnmarshalJSONFrom method (see docDecoder).
	from unmarshalerFromReach
}

// encoder carries the per-call state of an encode walk: the AppendFlags in
// effect, the color palette, and the indenter. It is passed by value to
// every encodeFunc. A nil clrs selects the colorless fast paths; a nil or
// disabled indentr produces compact output.
type encoder struct {
	flags   AppendFlags
	clrs    *Colors
	indentr *Indenter
}

// decoder carries the per-call state of a decode walk: the ParseFlags in
// effect, and, for a value that may hold one whose UnmarshalJSONFrom
// method is called, the document's own jsontext.Decoder for the method to
// read (see docDecoder). It is passed by value to every decodeFunc.
type decoder struct {
	flags ParseFlags
	doc   *docDecoder
}

// encodeFunc appends the JSON encoding of the value at p to b and returns
// the extended buffer. decodeFunc parses a value from b into the memory at
// p and returns the unconsumed remainder. In both, p addresses a value of
// the Go type the function was constructed for; the caller guarantees the
// type, so the functions read and write through p without checks.
type (
	encodeFunc func(encoder, []byte, unsafe.Pointer) ([]byte, error)
	decodeFunc func(decoder, []byte, unsafe.Pointer) ([]byte, error)
)

// emptyFunc reports whether the value at p should be omitted under the
// omitempty or omitzero tag options; emptyFuncOf and zeroFuncOf build them.
// sortFunc orders the indices of a slice of map keys, perm, by the keys,
// for SortMapKeys; constructMapCodec picks one by key type.
type (
	emptyFunc func(unsafe.Pointer) bool
	sortFunc  func(keys []reflect.Value, perm []int)
)

// Eventually consistent cache mapping go types to dynamically generated
// codecs.
//
// Note: using a uintptr as key instead of reflect.Type shaved ~15ns off of
// the ~30ns Marshal/Unmarshal functions which were dominated by the map
// lookup time for simple types like bool, int, etc..
var cache unsafe.Pointer // map[unsafe.Pointer]codec

func cacheLoad() map[unsafe.Pointer]codec {
	p := atomic.LoadPointer(&cache)
	return *(*map[unsafe.Pointer]codec)(unsafe.Pointer(&p))
}

func cacheStore(typ reflect.Type, cod codec, oldCodecs map[unsafe.Pointer]codec) {
	newCodecs := make(map[unsafe.Pointer]codec, len(oldCodecs)+1)
	newCodecs[typeid(typ)] = cod

	for t, c := range oldCodecs {
		newCodecs[t] = c
	}

	atomic.StorePointer(&cache, *(*unsafe.Pointer)(unsafe.Pointer(&newCodecs)))
}

func typeid(t reflect.Type) unsafe.Pointer {
	return (*iface)(unsafe.Pointer(&t)).ptr
}

func constructCachedCodec(t reflect.Type, cache map[unsafe.Pointer]codec) codec {
	c := constructCodec(t, structTypeCache{}, t.Kind() == reflect.Pointer)

	if inlined(t) {
		c.encode = constructInlineValueEncodeFunc(c.encode)
	} else if t.Kind() != reflect.Pointer && containsZeroOnCopy(t, map[reflect.Type]bool{}) {
		// As encoding/json does, copy a value that holds, by value, a
		// pointer-receiver IsZero field once, rather than once per
		// struct inside it (for example, per element of an array).
		c.encode = constructWritableCopyEncodeFunc(t, c.encode)
	}

	c.from = reachesUnmarshalerFrom(t, map[reflect.Type]bool{})
	cacheStore(t, c, cache)
	return c
}

type unmarshalerFromReach uint8

const (
	noUnmarshalerFrom unmarshalerFromReach = iota
	fromViaInterface
	fromConcreteType
)

// reachesUnmarshalerFrom checks whether t can reach an UnmarshalJSONFrom
// method by its concrete types or only through a pointer in an interface.
func reachesUnmarshalerFrom(t reflect.Type, seen map[reflect.Type]bool) unmarshalerFromReach {
	if jsonUnmarshalerFromType == nil || seen[t] {
		return noUnmarshalerFrom
	}
	seen[t] = true
	if t != numberType && implementsPointer(t, jsonUnmarshalerFromType) {
		return fromConcreteType
	}
	switch t.Kind() { //nolint:exhaustive // the kinds that hold other values
	case reflect.Interface:
		return fromViaInterface
	case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
		// A map's keys never use the method.
		return reachesUnmarshalerFrom(t.Elem(), seen)
	case reflect.Struct:
		var reach unmarshalerFromReach
		for i := range t.NumField() {
			reach = max(reach, reachesUnmarshalerFrom(t.Field(i).Type, seen))
			if reach == fromConcreteType {
				break
			}
		}
		return reach
	}
	return noUnmarshalerFrom
}

func constructCodec(t reflect.Type, seen structTypeCache, canAddr bool) (c codec) {
	// A named slice, array, map or pointer type can refer to itself (type
	// Tree map[string]Tree), as a struct can. Like a struct (see
	// constructStructType), it is registered in seen while its codec is
	// built, and a reference back to it gets a codec that calls the one
	// being built, once that is done. The entry is removed afterwards, so
	// that only a recursive reference pays for the indirection.
	if seen != nil && t.Name() != "" {
		switch t.Kind() { //nolint:exhaustive // the kinds that can recurse other than structs
		case reflect.Slice, reflect.Array, reflect.Map, reflect.Pointer:
			key := structTypeKey{typ: t, canAddr: canAddr}
			if st, ok := seen[key]; ok && st.pending != nil {
				return st.pending.indirect()
			}
			pending := new(codec)
			seen[key] = &structType{typ: t, pending: pending}
			defer func() {
				*pending = c
				delete(seen, key)
			}()
		}
	}

	switch t {
	case nullType, nil:
		c = codec{encode: encoder.encodeNull, decode: decoder.decodeNull}

	case numberType:
		c = codec{encode: encoder.encodeNumber, decode: decoder.decodeNumber}

	case bytesType:
		c = codec{encode: encoder.encodeBytes, decode: decoder.decodeBytes}

	case durationType:
		c = codec{encode: encoder.encodeDuration, decode: decoder.decodeDuration}

	case timeType:
		c = codec{encode: encoder.encodeTime, decode: decoder.decodeTime}

	case interfaceType:
		c = codec{encode: encoder.encodeInterface, decode: decoder.decodeInterface}

	case rawMessageType:
		c = codec{encode: encoder.encodeRawMessage, decode: decoder.decodeRawMessage}

	case numberPtrType:
		c = constructPointerCodec(numberPtrType, nil)

	case durationPtrType:
		c = constructPointerCodec(durationPtrType, nil)

	case timePtrType:
		c = constructPointerCodec(timePtrType, nil)

	case rawMessagePtrType:
		c = constructPointerCodec(rawMessagePtrType, nil)
	}

	if c.encode != nil {
		return c
	}

	switch t.Kind() {
	case reflect.Bool:
		c = codec{encode: encoder.encodeBool, decode: decoder.decodeBool}

	case reflect.Int:
		c = codec{encode: encoder.encodeInt, decode: decoder.decodeInt}

	case reflect.Int8:
		c = codec{encode: encoder.encodeInt8, decode: decoder.decodeInt8}

	case reflect.Int16:
		c = codec{encode: encoder.encodeInt16, decode: decoder.decodeInt16}

	case reflect.Int32:
		c = codec{encode: encoder.encodeInt32, decode: decoder.decodeInt32}

	case reflect.Int64:
		c = codec{encode: encoder.encodeInt64, decode: decoder.decodeInt64}

	case reflect.Uint:
		c = codec{encode: encoder.encodeUint, decode: decoder.decodeUint}

	case reflect.Uintptr:
		c = codec{encode: encoder.encodeUintptr, decode: decoder.decodeUintptr}

	case reflect.Uint8:
		c = codec{encode: encoder.encodeUint8, decode: decoder.decodeUint8}

	case reflect.Uint16:
		c = codec{encode: encoder.encodeUint16, decode: decoder.decodeUint16}

	case reflect.Uint32:
		c = codec{encode: encoder.encodeUint32, decode: decoder.decodeUint32}

	case reflect.Uint64:
		c = codec{encode: encoder.encodeUint64, decode: decoder.decodeUint64}

	case reflect.Float32:
		c = codec{encode: constructFloatEncodeFunc(t, encoder.encodeFloat32), decode: decoder.decodeFloat32}

	case reflect.Float64:
		encode := encodeFunc(encoder.encodeFloat64)
		if t != float64Type {
			encode = constructFloatEncodeFunc(t, encode)
		}
		c = codec{encode: encode, decode: decoder.decodeFloat64}

	case reflect.String:
		c = codec{encode: encoder.encodeString, decode: decoder.decodeString}

	case reflect.Interface:
		c = constructInterfaceCodec(t)

	case reflect.Array:
		c = constructArrayCodec(t, seen, canAddr)

	case reflect.Slice:
		c = constructSliceCodec(t, seen)

	case reflect.Map:
		c = constructMapCodec(t, seen)
		c.encode = constructMapCycleEncodeFunc(t, c.encode)

	case reflect.Struct:
		c = constructStructCodec(t, seen, canAddr)

	case reflect.Pointer:
		c = constructPointerCodec(t, seen)

	default:
		c = constructUnsupportedTypeCodec(t)
	}

	p := reflect.PointerTo(t)

	if encode := constructMethodEncodeFunc(t, canAddr, false); encode != nil {
		c.encode = encode
	}

	// As in encoding/json (Go 1.27), the methods rank UnmarshalJSONFrom,
	// then UnmarshalJSON, then UnmarshalText, and the next one, or the
	// type's own decoding, applies when UnmarshalJSONFrom declines.
	switch {
	case p.Implements(jsonUnmarshalerType):
		c.decode = constructJSONUnmarshalerDecodeFunc(t)
	case p.Implements(textUnmarshalerType):
		c.decode = constructTextUnmarshalerDecodeFunc(t)
	}
	if implementsPointer(t, jsonUnmarshalerFromType) {
		c.decodeNext = c.decode
		c.decode = constructJSONUnmarshalerFromDecodeFunc(t, c.decodeNext, false)
	}

	return c
}

// constructFloatEncodeFunc returns the encoder of a float of type t, other
// than float64, given encode, its encoder. encode reads the value as a
// float64, and so its *UnsupportedValueError for NaN or an infinity holds a
// float64; the encoder returned sets it to the value in its own type, as
// encoding/json does.
func constructFloatEncodeFunc(t reflect.Type, encode encodeFunc) encodeFunc {
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		b, err := encode(e, b, p)
		if uve, ok := err.(*UnsupportedValueError); ok { //nolint:errorlint // the float encoders' own error, never wrapped
			uve.Value = reflect.ValueOf(reflect.NewAt(t, p).Elem().Interface())
		}
		return b, err
	}
}

// constructIntKeyEncodeFunc returns the encoder of a map key of integer
// kind t without text methods: its decimal form, quoted, colored as a key.
func constructIntKeyEncodeFunc(t reflect.Type, seen structTypeCache) encodeFunc {
	return constructStringEncodeFunc(constructCodec(t, seen, false).encode, keyColor, false)
}

// constructStringEncodeFunc returns an encoder that writes the encoding of
// encode as a JSON string colored by color (see encodeToString). When
// nilPtr is set, the value is a pointer, and a nil pointer is written as
// null, not quoted, as encoding/json does for the "string" option.
func constructStringEncodeFunc(encode encodeFunc, color func(*Colors) []byte, nilPtr bool) encodeFunc {
	if nilPtr {
		return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
			if *(*unsafe.Pointer)(p) == nil {
				return e.clrs.appendNull(b), nil
			}
			return e.encodeToString(b, p, encode, color)
		}
	}
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return e.encodeToString(b, p, encode, color)
	}
}

func keyColor(c *Colors) []byte    { return c.Key }
func numberColor(c *Colors) []byte { return c.Number }
func boolColor(c *Colors) []byte   { return c.Bool }
func stringColor(c *Colors) []byte { return c.String }

func constructArrayCodec(t reflect.Type, seen structTypeCache, canAddr bool) codec {
	e := t.Elem()
	c := constructCodec(e, seen, canAddr)
	s := alignedSize(e)
	return codec{
		encode: constructArrayEncodeFunc(s, t, c.encode),
		decode: constructArrayDecodeFunc(s, t, c.decode),
	}
}

func constructArrayEncodeFunc(size uintptr, t reflect.Type, encode encodeFunc) encodeFunc {
	n := t.Len()
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return e.encodeArray(b, p, n, size, t, encode)
	}
}

func constructArrayDecodeFunc(size uintptr, t reflect.Type, decode decodeFunc) decodeFunc {
	n := t.Len()
	return func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return d.decodeArray(b, p, n, size, t, decode)
	}
}

func constructSliceCodec(t reflect.Type, seen structTypeCache) codec {
	e := t.Elem()
	s := alignedSize(e)

	if e.Kind() == reflect.Uint8 {
		// Go 1.7+ behavior: slices of byte types (and aliases) may override the
		// default encoding and decoding behaviors by implementing marshaler and
		// unmarshaler interfaces.
		p := reflect.PointerTo(e)
		c := codec{}

		// Slice elements are addressable, so pointer-receiver methods apply.
		c.encode = constructMethodEncodeFunc(e, true, false)

		// The pointer's method set includes the value methods, and
		// UnmarshalJSON takes precedence over UnmarshalText, as in
		// encoding/json (#119).
		switch {
		case implementsPointer(e, jsonUnmarshalerFromType):
			c.decode = constructCodec(e, seen, true).decode
		case p.Implements(jsonUnmarshalerType):
			c.decode = constructJSONUnmarshalerDecodeFunc(e)
		case p.Implements(textUnmarshalerType):
			c.decode = constructTextUnmarshalerDecodeFunc(e)
		}

		if c.encode != nil {
			c.encode = constructSliceEncodeFunc(s, t, c.encode)
		} else {
			c.encode = encoder.encodeBytes
		}

		switch {
		case c.decode != nil:
			c.decode = constructSliceDecodeFunc(s, t, c.decode)
		case t == bytesType:
			c.decode = decoder.decodeBytes
		default:
			c.decode = func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) {
				return d.decodeBytesOf(b, p, t)
			}
		}

		return c
	}

	c := constructCodec(e, seen, true)
	return codec{
		encode: constructSliceEncodeFunc(s, t, c.encode),
		decode: constructSliceDecodeFunc(s, t, c.decode),
	}
}

func constructSliceEncodeFunc(size uintptr, t reflect.Type, encode encodeFunc) encodeFunc {
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return e.encodeSlice(b, p, size, t, encode)
	}
}

func constructSliceDecodeFunc(size uintptr, t reflect.Type, decode decodeFunc) decodeFunc {
	return func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return d.decodeSlice(b, p, size, t, decode)
	}
}

func constructMapCodec(t reflect.Type, seen structTypeCache) codec {
	var (
		sortKeys sortFunc
		keyName  func(reflect.Value) (string, error)
	)
	k := t.Key()
	v := t.Elem()

	// Faster implementations for some common cases.
	switch {
	case k == stringType && v == interfaceType:
		return codec{
			encode: encoder.encodeMapStringInterface,
			decode: decoder.decodeMapStringInterface,
		}

	case k == stringType && v == rawMessageType:
		return codec{
			encode: encoder.encodeMapStringRawMessage,
			decode: decoder.decodeMapStringRawMessage,
		}
	}

	kc := codec{}
	vc := constructCodec(v, seen, false)

	// String-keyed maps of a few common value types get a specialized
	// encoder that ranges over the map directly instead of going through
	// reflect (see map.go). Decoding still uses the generic path built
	// below, so these cases fall through after setting the encoder.
	var encode encodeFunc
	switch {
	case k == stringType && v == stringType:
		encode = encoder.encodeMapStringString
	case k == stringType && v == boolType:
		encode = encoder.encodeMapStringBool
	case k == stringType && v == stringsType:
		encode = constructMapStringStringSliceEncodeFunc(vc.encode)
	}

	// Map keys are encoded as encoding/json does as of Go 1.27 (see
	// map.go). Keys are never addressable, so only value-receiver
	// methods apply, and MarshalJSONTo and MarshalJSON are never used for a
	// key. A key of string kind is written as its string, even when its type
	// has text methods, and one of integer kind without a text method as its
	// decimal form; both are handled here directly. Every other key is named
	// by keyName, once per key, for sorting and for writing.
	//
	// Members are sorted by name. Keys of a plain string type sort by their
	// raw string. Every other key, including a string-kind key whose type has
	// marshaling methods, sorts by its name as written, in which each invalid
	// UTF-8 byte has become U+FFFD.
	switch kind := k.Kind(); {
	case kind == reflect.String:
		kc.encode = encoder.encodeKey
		if hasMarshalingMethods(k) {
			sortKeys = func(keys []reflect.Value, perm []int) {
				sortKeysByName(keys, perm, func(k reflect.Value) string { return k.String() })
			}
		} else {
			sortKeys = sortStringKeys
		}

	case (isIntKind(kind) || isUintKind(kind)) && !k.Implements(textAppenderType) && !k.Implements(textMarshalerType):
		// The decimal form only: MarshalJSON is never used for a key, so
		// the key is encoded as its kind's plain type.
		kc.encode = constructIntKeyEncodeFunc(basicTypeOf(kind), seen)
		if isIntKind(kind) {
			sortKeys = func(keys []reflect.Value, perm []int) {
				sort.Sort(permByLess{keys, perm, func(a, b reflect.Value) bool { return intStringsAreSorted(a.Int(), b.Int()) }})
			}
		} else {
			sortKeys = func(keys []reflect.Value, perm []int) {
				sort.Sort(permByLess{keys, perm, func(a, b reflect.Value) bool { return uintStringsAreSorted(a.Uint(), b.Uint()) }})
			}
		}

	default:
		// Named from the key's reflect.Value, which also covers pointer and
		// pointer-shaped keys, whose reflect.Value holds the key itself
		// rather than its address. A key that cannot be named fails when
		// the map has members; an empty map is "{}" whatever its key type.
		keyName = constructKeyNameFunc(k)
	}

	kc.decode = constructMapKeyDecodeFunc(k, nil)

	if inlined(v) {
		vc.encode = constructInlineValueEncodeFunc(vc.encode)
	}

	if encode == nil {
		encode = constructMapEncodeFunc(t, mapKeyEncoding{
			encode:      kc.encode,
			sort:        sortKeys,
			name:        keyName,
			keys:        reflect.SliceOf(k),
			vals:        reflect.SliceOf(v),
			inlineValue: inlined(v),
		}, vc.encode)
	}

	return codec{
		encode: encode,
		decode: constructMapDecodeFunc(t, kc.decode, vc.decode),
	}
}

// constructMapKeyDecodeFunc returns the decoder of a map key of type t, as
// Go 1.27's encoding/json decodes one (#107). It decodes the key from the
// member name, a JSON string, by the first that applies:
//
//   - A type whose pointer has UnmarshalText decodes the name with it.
//     UnmarshalJSON is never used for a key.
//   - A string is the name, and so is the value of an interface without
//     methods.
//   - An integer or a float is parsed from the name as the string option
//     parses a quoted number (see decodeStringOption): in Go's syntax, so
//     that "+1" and "01" are 1, with "null" its zero value.
//   - A slice of bytes, which a key can only point to, is decoded from
//     base64, whatever methods its element type has.
//   - A pointer is allocated, and what it points to is decoded as a key.
//   - Any other type, and a pointer that points to itself, is an
//     *UnmarshalTypeError for a JSON string.
//
// seen holds the pointer types already followed, which is nil at first.
func constructMapKeyDecodeFunc(t reflect.Type, seen map[reflect.Type]bool) decodeFunc {
	switch kind := t.Kind(); {
	case reflect.PointerTo(t).Implements(textUnmarshalerType):
		return constructTextUnmarshalerDecodeFunc(t)
	case kind == reflect.String:
		return decoder.decodeString
	case kind == reflect.Interface && t.NumMethod() == 0:
		return decoder.decodeInterfaceKey
	case isIntKind(kind), isUintKind(kind), kind == reflect.Float32, kind == reflect.Float64:
		return func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) {
			return d.decodeStringOption(b, p, t)
		}
	case kind == reflect.Slice && t.Elem().Kind() == reflect.Uint8:
		return func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) {
			return d.decodeBytesOf(b, p, t)
		}
	case kind == reflect.Pointer && !seen[t]:
		if seen == nil {
			seen = make(map[reflect.Type]bool)
		}
		seen[t] = true
		return constructPointerDecodeFunc(t.Elem(), constructMapKeyDecodeFunc(t.Elem(), seen))
	}
	return func(d decoder, b []byte, _ unsafe.Pointer) ([]byte, error) {
		return d.decodeUnsupportedMapKey(b, t)
	}
}

// mapKeyEncoding is how a map's keys are written, with what reading its
// entries needs. Either encode writes a key from its address and sort, if
// set, orders them for SortMapKeys; or name returns a key's member name from
// its reflect.Value, computed once per key for both sorting and writing.
type mapKeyEncoding struct {
	encode encodeFunc
	sort   sortFunc
	name   func(reflect.Value) (string, error)
	// keys and vals are the types of slices of the map's keys and values,
	// which its entries are read into (see mapIter).
	keys, vals reflect.Type
	// inlineValue reports that a value is pointer-shaped, so that its
	// encoder takes the value itself, not its address (see inlined).
	inlineValue bool
}

func constructMapEncodeFunc(t reflect.Type, keys mapKeyEncoding, encodeValue encodeFunc) encodeFunc {
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return e.encodeMap(b, p, t, keys, encodeValue)
	}
}

func constructMapDecodeFunc(t reflect.Type, decodeKey, decodeValue decodeFunc) decodeFunc {
	kt := t.Key()
	vt := t.Elem()
	return func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return d.decodeMap(b, p, t, kt, vt, decodeKey, decodeValue)
	}
}

func constructStructCodec(t reflect.Type, seen structTypeCache, canAddr bool) codec {
	st := constructStructType(t, seen, canAddr)
	return codec{
		encode: constructStructEncodeFunc(st),
		decode: constructStructDecodeFunc(st),
	}
}

// structTypeKey identifies a structType within one codec construction.
// Which marshaling methods a field uses, and how its IsZero method is
// called, depend on whether the struct is addressable, so a type reached
// both addressably (behind a pointer, in a slice) and not (by value, in a
// map) gets a structType for each.
type structTypeKey struct {
	typ     reflect.Type
	canAddr bool
}

// structTypeCache holds the structTypes built during one codec
// construction. It also stops the recursion of types that refer to
// themselves.
type structTypeCache map[structTypeKey]*structType

func constructStructType(t reflect.Type, seen structTypeCache, canAddr bool) *structType {
	// Used for preventing infinite recursion on types that have pointers to
	// themselves.
	key := structTypeKey{typ: t, canAddr: canAddr}
	st := seen[key]

	if st == nil {
		st = &structType{
			fields:      make([]structField, 0, t.NumField()),
			fieldsIndex: make(map[string]*structField),
			ficaseIndex: make(map[string]*structField),
			typ:         t,
		}

		seen[key] = st
		var bfs []int
		st.fields, bfs, st.fallback, st.format = appendStructFields(st.fields, t, seen, canAddr)

		for i := range st.fields {
			if st.fields[i].flags&fieldZeroOnCopy != 0 {
				st.encodeCopy = true
			}
		}
		st.encodeCheck = st.encodeCopy || st.format != nil

		for i := range st.fields {
			f := &st.fields[i]
			st.fieldsIndex[f.name] = f
		}

		// A member whose name matches no field exactly is decoded into the
		// first field, in breadth-first order, whose name matches it in
		// another case (strings.EqualFold), unless that field is strict,
		// as in encoding/json.
		var scratch [64]byte
		for _, i := range bfs {
			f := &st.fields[i]
			if f.caseStrict {
				continue // decoded only from its exact name
			}
			folded := string(appendFoldedName(scratch[:0], []byte(f.name)))
			if _, exists := st.ficaseIndex[folded]; !exists {
				st.ficaseIndex[folded] = f
			}
		}
	}

	return st
}

func constructStructEncodeFunc(st *structType) encodeFunc {
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		// The struct's fields are read here, not when the closure is built:
		// a struct type that refers to itself gets its encoder before its
		// fields, and so encodeCopy and format, are known. One check
		// covers both, for the common struct that has neither.
		if st.encodeCheck {
			if st.format != nil {
				return b, st.format.marshalError()
			}
			// A struct already inside a writable copy (a copied root or
			// struct, or a map value) is not copied again.
			if st.encodeCopy && e.flags&writableCopy == 0 {
				c := reflect.New(st.typ)
				c.Elem().Set(reflect.NewAt(st.typ, p).Elem())
				p = c.UnsafePointer()
				e.flags |= writableCopy
			}
		}
		return e.encodeStruct(b, p, st)
	}
}

func constructStructDecodeFunc(st *structType) decodeFunc {
	return func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return d.decodeStruct(b, p, st)
	}
}

// constructEmbeddedStructPointerEmptyFunc wraps the emptiness check of a
// field promoted through an embedded struct pointer. Like the codec wrapper
// above, the returned function receives the address of the pointer word in
// the outer struct: it dereferences the pointer and applies empty at the
// field's offset within the embedded struct. A nil pointer is reported as
// empty. Nested pointer embeds compose naturally, because each level wraps
// the function produced by the level below. See issue #59.
func constructEmbeddedStructPointerEmptyFunc(offset uintptr, empty emptyFunc) emptyFunc {
	return func(p unsafe.Pointer) bool {
		p = *(*unsafe.Pointer)(p)
		if p == nil {
			return true
		}
		return empty(unsafe.Pointer(uintptr(p) + offset))
	}
}

func constructEmbeddedStructPointerEncodeFunc(t reflect.Type, unexported bool, offset uintptr, encode encodeFunc) encodeFunc {
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return e.encodeEmbeddedStructPointer(b, p, t, unexported, offset, encode)
	}
}

func constructEmbeddedStructPointerDecodeFunc(t reflect.Type, unexported bool, offset uintptr, decode decodeFunc) decodeFunc {
	return func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return d.decodeEmbeddedStructPointer(b, p, t, unexported, offset, decode)
	}
}

// embedStep is a struct embedded in another, on the way from a struct type
// to a field promoted from it.
type embedStep struct {
	// typ is the embedded struct type.
	typ reflect.Type

	// offset is the byte offset of the embedding field in the struct that
	// embeds it: of the embedded struct when embedded by value, or of the
	// pointer word when embedded by pointer.
	offset uintptr

	// pointer reports that the struct is embedded by pointer.
	pointer bool

	// unexported reports that the embedding field is unexported. Decoding
	// cannot allocate through such a pointer when it is nil.
	unexported bool
}

// promoteThroughPointer adapts a field promoted through an embedded struct
// pointer. On return, offset addresses the pointer word in the outer struct,
// fieldViaPointer is set, and ptrOffset holds the field's offset from the pointer
// target, so the struct encoders can read the pointer, omit the field when it
// is nil, and otherwise call the codec on the dereferenced address, all
// without an intermediate wrapper (#70).
//
// The decode side keeps the wrapper at every level, because decoding must
// allocate the embedded struct when the pointer is nil. The emptiness check
// is wrapped in two cases: a field tagged omitempty or omitzero must be
// tested through the pointer (#59), and a field that is not omitempty but is itself promoted
// through a further embedded pointer needs a check that the inner pointer is
// non-nil, since the encoders read only the outermost pointer word, so that
// check becomes a synthesized omitempty. The inner dereference that such a
// field needed moves into an encode wrapper. Each level wraps the function
// from the level below, so deeper chains compose.
func promoteThroughPointer(step embedStep, subfield structField) structField {
	typ, unexported := step.typ, step.unexported

	subfield.codec.decode = constructEmbeddedStructPointerDecodeFunc(typ, unexported, subfield.offset, subfield.codec.decode)

	switch {
	case subfield.flags&fieldOmitEmpty != 0:
		subfield.empty = constructEmbeddedStructPointerEmptyFunc(subfield.offset, subfield.empty)
	case subfield.flags&fieldViaPointer != 0:
		subfield.empty = constructEmbeddedStructPointerEmptyFunc(subfield.offset, pointerIsNil)
		subfield.flags |= fieldOmitEmpty
	}

	if subfield.flags&fieldViaPointer != 0 {
		subfield.codec.encode = constructEmbeddedStructPointerEncodeFunc(typ, unexported, subfield.ptrOffset, subfield.codec.encode)
	}

	subfield.flags |= fieldViaPointer
	subfield.ptrOffset = subfield.offset
	subfield.offset = step.offset
	return subfield
}

// pointerIsNil is the emptiness check for a pointer word. It is the
// building block promoteThroughPointer uses for inner embedded pointers.
func pointerIsNil(p unsafe.Pointer) bool { return *(*unsafe.Pointer)(p) == nil }

// appendStructFields appends to fields those of the struct type t, and of
// the structs it embeds, that encoding/json encodes and decodes, in the
// order it writes them. It also returns the indexes in fields of those it
// appended, in breadth-first order, the order in which encoding/json
// chooses among fields whose names match a member's in another case, t's
// catch-all field, if it has one, and its first field with a format
// option, if any.
func appendStructFields(fields []structField, t reflect.Type, seen structTypeCache, canAddr bool) (_ []structField, bfs []int, fallback *structFallback, format *unsupportedFormat) {
	base := len(fields)
	cands, fallbacks, format := structFieldCandidates(t, canAddr)
	// As in json/v2, the least deep catch-all field is used, unless
	// another is as shallow, when none is.
	if n := len(fallbacks); n == 1 || n > 1 && len(fallbacks[0].index) != len(fallbacks[1].index) {
		fallback = newStructFallback(&fallbacks[0], seen)
	}
	dominant := dominantFieldCandidates(cands)
	for _, c := range dominant {
		fields = append(fields, c.structField(seen))
	}
	bfs = make([]int, len(dominant))
	for i := range bfs {
		bfs[i] = i
	}
	slices.SortFunc(bfs, func(x, y int) int { return cmp.Compare(dominant[x].order, dominant[y].order) })
	for i := range bfs {
		bfs[i] += base
	}

	for i := range fields {
		fields[i].json = encodeString(fields[i].name, 0)
		fields[i].html = encodeString(fields[i].name, EscapeHTML)
		fields[i].keyPlain = "," + fields[i].json + ":"
		fields[i].keyPlainHTML = "," + fields[i].html + ":"
		fields[i].keyIndent = fields[i].json + ": "
		fields[i].keyIndentHTML = fields[i].html + ": "
	}
	return fields, bfs, fallback, format
}

// fieldCandidate is a field of a struct type, or of a struct it embeds,
// that encoding/json would encode or decode unless another field with the
// same name dominates it.
type fieldCandidate struct {
	field reflect.StructField

	// path lists the structs embedded on the way to field, outermost first,
	// and index the indexes of the fields on the way, field's last.
	path  []embedStep
	index []int

	// order is the candidate's position in the breadth-first search.
	order int

	name                                            string
	tag, omitEmpty, omitZero, stringify, caseStrict bool

	// canAddr reports that the field is addressable: the struct type is,
	// or path has a pointer.
	canAddr bool
}

// structFieldCandidates returns the candidate fields of root, in the order
// of encoding/json's breadth-first search, adapted from json/v2's
// makeStructFields (see dominantFieldCandidates for its license), so
// that a struct embedded more than once, or in itself, contributes as it
// does there: its own fields each time, at their depth, but the structs it
// embeds only the first time it is reached.
//
// It also returns, in the same order, the candidate catch-all fields: maps
// with string keys and RawMessages with the embed option and no name. And
// it returns the first candidate with a format option, if any, as
// encoding/json finds it: among all the candidates, before dominance.
func structFieldCandidates(root reflect.Type, canAddr bool) (cands, fallbacks []fieldCandidate, format *unsupportedFormat) {
	type queueEntry struct {
		typ           reflect.Type
		path          []embedStep
		index         []int
		canAddr       bool
		visitChildren bool
	}
	queue := []queueEntry{{typ: root, canAddr: canAddr, visitChildren: true}}
	visited := map[reflect.Type]bool{root: true}

	for qi := 0; qi < len(queue); qi++ {
		qe := queue[qi]
		t := qe.typ

		for i, n := 0, t.NumField(); i < n; i++ {
			f := t.Field(i)

			anonymous := f.Anonymous
			unexported := len(f.PkgPath) != 0
			if unexported && !anonymous { // unexported
				continue
			}

			tag := parseJSONTag(f.Tag.Get("json"))
			if tag.ignored {
				continue
			}
			tag.dropEmbedOptions()
			name, isTag := f.Name, tag.hasName
			if isTag {
				name = tag.name
			}
			omitEmpty, omitZero, stringifyEnabled := tag.omitEmpty, tag.omitZero, tag.stringify
			caseStrict := tag.caseStrict

			if unexported && isTag && unexportedNamedFieldDropped(f.Type, omitZero) {
				continue
			}

			index := append(slices.Clip(qe.index), i)

			// A Go embedded field, or one tagged with json/v2's embed
			// option, without a name: a struct, or unnamed pointer to one,
			// has its fields inlined.
			if (anonymous || tag.embed) && !isTag { // embedded
				typ := f.Type
				ptr := f.Type.Kind() == reflect.Pointer && f.Type.Name() == ""

				if ptr {
					typ = f.Type.Elem()
				}

				if typ.Kind() == reflect.Struct {
					// The embedded struct's fields are looked up by offset
					// from the address of the outer struct. Fields reached
					// through an embedded pointer are addressable, whatever
					// the outer struct is.
					if qe.visitChildren {
						queue = append(queue, queueEntry{
							typ:           typ,
							path:          append(slices.Clip(qe.path), embedStep{typ: typ, offset: f.Offset, pointer: ptr, unexported: unexported}),
							index:         index,
							canAddr:       qe.canAddr || ptr,
							visitChildren: !visited[typ],
						})
					}
					visited[typ] = true
					continue
				}

				if unexported { // ignore unexported non-struct types
					continue
				}

				if tag.embed && isFallbackType(typ) {
					fallbacks = append(fallbacks, fieldCandidate{field: f, path: qe.path, index: index})
					continue
				}
			}

			if tag.format && format == nil {
				format = &unsupportedFormat{typ: t, field: f.Name}
			}
			cands = append(cands, fieldCandidate{
				field:      f,
				path:       qe.path,
				index:      index,
				name:       name,
				tag:        isTag,
				omitEmpty:  omitEmpty,
				omitZero:   omitZero,
				stringify:  stringifyEnabled,
				caseStrict: caseStrict,
				canAddr:    qe.canAddr,
				order:      len(cands),
			})
		}
	}
	return cands, fallbacks, format
}

// dominantFieldCandidates returns, of each set of candidates with the same
// name, the one that encoding/json uses, in the order it writes them (by
// index). Of the fields with a name, those least deeply embedded are
// considered: the one used is the only one, or the only one tagged with
// the name; otherwise none is.
//
// It, structFieldCandidates and boolsCompare are adapted from Go's
// encoding/json/v2 (fields.go):
//
// Copyright 2021 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE-GO file.
func dominantFieldCandidates(cands []fieldCandidate) []fieldCandidate {
	slices.SortStableFunc(cands, func(x, y fieldCandidate) int {
		return cmp.Or(
			strings.Compare(x.name, y.name),
			cmp.Compare(len(x.index), len(y.index)),
			boolsCompare(!x.tag, !y.tag))
	})
	dominant := cands[:0]
	for len(cands) > 0 {
		n := 1
		for n < len(cands) && cands[n].name == cands[0].name {
			n++
		}
		if n == 1 || len(cands[0].index) != len(cands[1].index) || cands[0].tag != cands[1].tag {
			dominant = append(dominant, cands[0])
		}
		cands = cands[n:]
	}
	slices.SortFunc(dominant, func(x, y fieldCandidate) int { return slices.Compare(x.index, y.index) })
	return dominant
}

func boolsCompare(x, y bool) int {
	switch {
	case x == y:
		return 0
	case !x:
		return -1
	default:
		return +1
	}
}

// structField returns the structField for c, at its offset from the
// address of the struct type whose field it is.
func (c *fieldCandidate) structField(seen structTypeCache) structField {
	f := c.field
	co := constructCodec(f.Type, seen, c.canAddr)

	if c.stringify {
		// Streaming methods receive the string option themselves.
		// Number is encoded and decoded here without its methods.
		isNumber := f.Type == numberType || f.Type == numberPtrType
		wrapEncode := isNumber
		if !isNumber {
			if encode := constructMethodEncodeFunc(f.Type, c.canAddr, true); encode != nil {
				co.encode = encode
			} else {
				wrapEncode = constructMethodEncodeFunc(f.Type, c.canAddr, false) == nil
			}
		}
		wrapDecode := !hasUnmarshalingMethods(f.Type) || isNumber
		co = stringify(&f, co, wrapEncode, wrapDecode)
		if decode := constructStringTaggedUnmarshalerFromDecodeFunc(f.Type, seen); decode != nil {
			co.decode = decode
		}
	}

	var flags fieldFlags
	empty := omitFuncOf(f.Type, c.omitEmpty, c.omitZero)
	if c.omitEmpty || c.omitZero {
		flags |= fieldOmitEmpty
	}
	if c.omitZero && !c.canAddr && hasPointerIsZero(f.Type) {
		flags |= fieldZeroOnCopy
	}

	sf := structField{
		codec:      co,
		offset:     f.Offset,
		empty:      empty,
		flags:      flags,
		caseStrict: c.caseStrict,
		name:       c.name,
		typ:        f.Type,
		zero:       reflect.Zero(f.Type),
	}

	// Promote the field through each embedded struct, innermost first.
	for k := len(c.path) - 1; k >= 0; k-- {
		if step := c.path[k]; step.pointer {
			sf = promoteThroughPointer(step, sf)
		} else {
			sf.offset += step.offset
		}
	}
	return sf
}

// wrapEncode and wrapDecode select the directions the option applies to: a
// field handled by a method is encoded or decoded by the method, which
// receives the option if it is a streaming method.
func stringify(f *reflect.StructField, c codec, wrapEncode, wrapDecode bool) codec {
	// https://golang.org/pkg/encoding/json/#Marshal
	//
	// The "string" option signals that a field is stored as JSON inside
	// a JSON-encoded string. It applies only to fields of string,
	// floating point, integer, or boolean types. This extra level of
	// encoding is sometimes used when communicating with JavaScript
	// programs:
	//
	// The quoted value is colored as its value would be: Number for
	// integers and floats, Bool, String. A nil pointer is null.
	typ := f.Type
	ptr := typ.Kind() == reflect.Pointer

	if ptr {
		typ = typ.Elem()
	}

	switch typ.Kind() {
	case reflect.Int,
		reflect.Int8,
		reflect.Int16,
		reflect.Int32,
		reflect.Int64,
		reflect.Uint,
		reflect.Uintptr,
		reflect.Uint8,
		reflect.Uint16,
		reflect.Uint32,
		reflect.Uint64:
		if wrapEncode {
			c.encode = constructStringEncodeFunc(c.encode, numberColor, ptr)
		}
		if wrapDecode {
			c.decode = constructStringOptionDecodeFunc(typ, ptr)
		}
	case reflect.Bool,
		reflect.Float32,
		reflect.Float64,
		reflect.String:
		if wrapEncode {
			color := numberColor
			switch typ.Kind() { //nolint:exhaustive // the kinds of this case
			case reflect.Bool:
				color = boolColor
			case reflect.String:
				color = stringColor
			}
			encode := c.encode
			if typ == numberType {
				// A Number is written quoted, and an invalid one fails
				// naming the quoted value, as in encoding/json.
				color = numberColor
				encode = encoder.encodeQuotedNumber
				if ptr {
					encode = constructPointerEncodeFunc(numberPtrType, encode)
				}
			}
			c.encode = constructStringEncodeFunc(encode, color, ptr)
		}
		switch {
		case wrapDecode && typ == numberType:
			c.decode = decoder.decodeStringTaggedNumber
			if ptr {
				c.decode = constructPointerDecodeFunc(numberType, c.decode)
			}
		case wrapDecode:
			c.decode = constructStringOptionDecodeFunc(typ, ptr)
		}
	}

	return c
}

func encodeString(s string, flags AppendFlags) string {
	b := make([]byte, 0, len(s)+2)
	e := encoder{flags: flags}
	b = e.doEncodeString(b, unsafe.Pointer(&s))
	return *(*string)(unsafe.Pointer(&b))
}

func constructPointerCodec(t reflect.Type, seen structTypeCache) codec {
	e := t.Elem()
	c := constructCodec(e, seen, true)
	return codec{
		encode: constructPointerEncodeFunc(t, c.encode),
		decode: constructPointerDecodeFunc(e, c.decode),
	}
}

func constructPointerEncodeFunc(t reflect.Type, encode encodeFunc) encodeFunc {
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return e.encodePointer(b, p, t, encode)
	}
}

func constructPointerDecodeFunc(t reflect.Type, decode decodeFunc) decodeFunc {
	return func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return d.decodePointer(b, p, t, decode)
	}
}

func constructInterfaceCodec(t reflect.Type) codec {
	return codec{
		encode: constructMaybeEmptyInterfaceEncoderFunc(t),
		decode: constructMaybeEmptyInterfaceDecoderFunc(t),
	}
}

func constructMaybeEmptyInterfaceEncoderFunc(t reflect.Type) encodeFunc {
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return e.encodeMaybeEmptyInterface(b, p, t)
	}
}

func constructMaybeEmptyInterfaceDecoderFunc(t reflect.Type) decodeFunc {
	return func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return d.decodeMaybeEmptyInterface(b, p, t)
	}
}

func constructUnsupportedTypeCodec(t reflect.Type) codec {
	return codec{
		encode: constructUnsupportedTypeEncodeFunc(t),
		decode: constructUnsupportedTypeDecodeFunc(t),
	}
}

func constructUnsupportedTypeEncodeFunc(t reflect.Type) encodeFunc {
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return e.encodeUnsupportedTypeError(b, p, t)
	}
}

// constructUnsupportedTypeDecodeFunc returns the decoder of a type that
// can't be decoded into, such as a channel, a function or a complex
// number: null leaves the value as it is, as in encoding/json, and any
// other value is an *UnmarshalTypeError.
func constructUnsupportedTypeDecodeFunc(t reflect.Type) decodeFunc {
	return func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		if hasNullPrefix(b) {
			return b[4:], nil
		}
		return d.decodeUnmarshalTypeError(b, p, t)
	}
}

func constructJSONMarshalerEncodeFunc(t reflect.Type, pointer bool) encodeFunc {
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return e.encodeJSONMarshaler(b, p, t, pointer)
	}
}

func constructJSONUnmarshalerDecodeFunc(t reflect.Type) decodeFunc {
	return func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return d.decodeJSONUnmarshaler(b, p, t)
	}
}

// constructStringTaggedUnmarshalerFromDecodeFunc returns the decoder of a
// struct field of type ft with the string option, where ft, or the type
// it points to, has json/v2's UnmarshalJSONFrom (other than Number, which
// is decoded here without it), or nil for any other type. As in
// encoding/json, the method is called with the option among its options;
// if it declines, the value is decoded as the field would be without the
// method: with UnmarshalJSON or UnmarshalText, which take precedence over
// the option, or else with the option, where it applies. A pointer is
// handled as for any type with the option.
func constructStringTaggedUnmarshalerFromDecodeFunc(ft reflect.Type, seen structTypeCache) decodeFunc {
	typ, ptr := ft, ft.Kind() == reflect.Pointer
	if ptr {
		typ = typ.Elem()
	}
	if typ == numberType || !implementsPointer(typ, jsonUnmarshalerFromType) {
		return nil
	}
	next := constructCodec(typ, seen, true).decodeNext
	if !implementsAny(typ, jsonUnmarshalerType, textUnmarshalerType) {
		switch typ.Kind() { //nolint:exhaustive // the kinds the option applies to
		case reflect.Bool, reflect.String, reflect.Float32, reflect.Float64,
			reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uintptr, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			next = constructStringOptionDecodeFunc(typ, false)
		}
	}
	decode := constructJSONUnmarshalerFromDecodeFunc(typ, next, true)
	if ptr {
		return constructStringOptionPointerDecodeFunc(typ, decode)
	}
	return decode
}

func constructTextMarshalerEncodeFunc(t reflect.Type, pointer bool) encodeFunc {
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return e.encodeTextMarshaler(b, p, t, pointer)
	}
}

// constructJSONMarshalerToEncodeFunc returns the encoder of a value of type
// t with json/v2's MarshalJSONTo, of *T if pointer is set, of a value that
// is addressable if canAddr is set (see encodeJSONMarshalerTo).
func constructJSONMarshalerToEncodeFunc(t reflect.Type, pointer, canAddr, stringTag bool) encodeFunc {
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return e.encodeJSONMarshalerTo(b, p, t, pointer, canAddr, stringTag)
	}
}

func constructTextAppenderEncodeFunc(t reflect.Type, pointer bool) encodeFunc {
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return e.encodeTextAppender(b, p, t, pointer)
	}
}

// constructMethodEncodeFunc returns the encodeFunc for a value of type t that
// marshals itself, or nil if t's own encoding applies. As in encoding/json
// (Go 1.27), the methods rank MarshalJSONTo, MarshalJSON, AppendText, then MarshalText;
// each counts when t has it, or when *t has it and the value is addressable
// (canAddr). The first method found wins, so an addressable value whose
// pointer has MarshalJSON uses it even if t itself has MarshalText. If
// stringTag is set, only a method that receives the option is selected.
func constructMethodEncodeFunc(t reflect.Type, canAddr, stringTag bool) encodeFunc {
	methods := [...]struct {
		iface     reflect.Type
		construct func(reflect.Type, bool) encodeFunc
	}{
		{jsonMarshalerToType, func(t reflect.Type, pointer bool) encodeFunc {
			return constructJSONMarshalerToEncodeFunc(t, pointer, canAddr, stringTag)
		}},
		{jsonMarshalerType, constructJSONMarshalerEncodeFunc},
		{textAppenderType, constructTextAppenderEncodeFunc},
		{textMarshalerType, constructTextMarshalerEncodeFunc},
	}

	if t.Kind() == reflect.Interface {
		// An interface value is encoded by its dynamic type, whose own
		// methods apply. encoding/json makes one exception, when the
		// interface is exactly one of the marshaler interfaces and holds a
		// nil pointer: it calls that interface's method on the nil pointer,
		// which may handle a nil receiver.
		for _, m := range methods {
			if !stringTag && m.iface != nil && t == m.iface {
				return constructNilPointerMethodEncodeFunc(t, m.construct(t, false))
			}
		}
		return nil
	}

	p := reflect.PointerTo(t)
	for _, m := range methods {
		if m.iface == nil || stringTag && m.iface != jsonMarshalerToType {
			continue
		}
		switch {
		case t.Implements(m.iface):
			return m.construct(t, false)
		case canAddr && p.Implements(m.iface):
			return m.construct(t, true)
		}
	}
	// A defined pointer has no methods of its own. A single pointer
	// passes the string option to its element's MarshalJSONTo method.
	if stringTag && t.Kind() == reflect.Pointer && t.Elem().Kind() != reflect.Pointer {
		elem := t.Elem()
		if implementsPointer(elem, jsonMarshalerToType) {
			encode := constructMethodEncodeFunc(elem, true, true)
			return constructPointerEncodeFunc(t, encode)
		}
	}
	return nil
}

// constructNilPointerMethodEncodeFunc returns the encoder for a field of the
// marshaler interface t: method, which calls t's method, for a non-nil
// interface holding a nil pointer, and the dynamic type's encoder otherwise.
func constructNilPointerMethodEncodeFunc(t reflect.Type, method encodeFunc) encodeFunc {
	dynamic := constructMaybeEmptyInterfaceEncoderFunc(t)
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		if v := reflect.NewAt(t, p).Elem(); !v.IsNil() && v.Elem().Kind() == reflect.Pointer && v.Elem().IsNil() {
			var err error
			b, err = method(e, b, p)
			return b, nilReceiverError(err, t)
		}
		return dynamic(e, b, p)
	}
}

// nilReceiverTypes maps each marshaler interface whose method encoding/json
// calls on a nil pointer to the receiver type its errors then name. It
// cannot call the method on the nil pointer itself, so it wraps the
// pointer in a struct that embeds the interface and calls the method
// promoted from there: a *MarshalerError names that struct's pointer type.
var nilReceiverTypes = map[reflect.Type]reflect.Type{
	jsonMarshalerType: reflect.TypeFor[*struct{ Marshaler }](),
	textMarshalerType: reflect.TypeFor[*struct{ encoding.TextMarshaler }](),
	textAppenderType:  reflect.TypeFor[*struct{ encoding.TextAppender }](),
}

// nilReceiverError returns err, the error of the method of the interface
// type t called on a nil pointer, naming the receiver type encoding/json
// names; see nilReceiverTypes.
func nilReceiverError(err error, t reflect.Type) error {
	w := nilReceiverTypes[t]
	if w == nil {
		return err
	}
	switch err := err.(type) { //nolint:errorlint // errors made here, never wrapped
	case *MarshalerError:
		err.Type = w
	case *depthError:
		if err.method != "" {
			err.v = reflect.Zero(w)
		}
	}
	return err
}

// hasMarshalingMethods reports whether t, or a pointer to t, implements any
// of the marshaling or unmarshaling interfaces encoding/json recognizes.
// encoding/json (Go 1.27) sorts a map whose key type has any of them by
// written member name rather than by raw key.
func hasMarshalingMethods(t reflect.Type) bool {
	return implementsAny(t,
		jsonMarshalerToType, jsonMarshalerType, textAppenderType, textMarshalerType,
		jsonUnmarshalerFromType, jsonUnmarshalerType, textUnmarshalerType)
}

// hasMarshalerMethods reports whether t, or a pointer to t, implements a
// marshal interface encoding/json recognizes. Unlike hasMarshalingMethods,
// it leaves out the unmarshal interfaces.
func hasMarshalerMethods(t reflect.Type) bool {
	return implementsAny(t, jsonMarshalerToType, jsonMarshalerType, textAppenderType, textMarshalerType)
}

// hasUnmarshalingMethods reports whether t, or a pointer to t, implements
// an unmarshaling interface that the decoder calls.
func hasUnmarshalingMethods(t reflect.Type) bool {
	return implementsAny(t, jsonUnmarshalerFromType, jsonUnmarshalerType, textUnmarshalerType)
}

// implementsPointer reports whether *t implements iface, which is false
// for a nil iface, an interface absent from this build.
func implementsPointer(t, iface reflect.Type) bool {
	return iface != nil && reflect.PointerTo(t).Implements(iface)
}

// implementsAny reports whether t or *t implements any of ifaces. A nil
// entry, an interface absent from this build, is skipped.
func implementsAny(t reflect.Type, ifaces ...reflect.Type) bool {
	p := reflect.PointerTo(t)
	for _, iface := range ifaces {
		if iface != nil && (t.Implements(iface) || p.Implements(iface)) {
			return true
		}
	}
	return false
}

// basicTypeOf returns the predeclared type of an integer kind, so that a
// named integer type can be encoded without its methods.
func basicTypeOf(kind reflect.Kind) reflect.Type {
	switch kind {
	case reflect.Int:
		return reflect.TypeFor[int]()
	case reflect.Int8:
		return reflect.TypeFor[int8]()
	case reflect.Int16:
		return reflect.TypeFor[int16]()
	case reflect.Int32:
		return reflect.TypeFor[int32]()
	case reflect.Int64:
		return reflect.TypeFor[int64]()
	case reflect.Uint:
		return reflect.TypeFor[uint]()
	case reflect.Uint8:
		return reflect.TypeFor[uint8]()
	case reflect.Uint16:
		return reflect.TypeFor[uint16]()
	case reflect.Uint32:
		return reflect.TypeFor[uint32]()
	case reflect.Uint64:
		return reflect.TypeFor[uint64]()
	case reflect.Uintptr:
		return reflect.TypeFor[uintptr]()
	}
	panic("jsoncolor: basicTypeOf: not an integer kind: " + kind.String())
}

// sortKeysByName sorts perm, the indices of map keys, by the keys' member
// names, as encoding/json (Go 1.27) sorts keys that are not of a plain
// string type: by the name as written, in which each invalid UTF-8 byte
// has become U+FFFD. name returns a key's unescaped name; it is called
// once per key.
func sortKeysByName(keys []reflect.Value, perm []int, name func(reflect.Value) string) {
	names := make([]string, len(keys))
	for i, k := range keys {
		names[i] = toValidUTF8(name(k))
	}
	sort.Sort(permByName{perm: perm, names: names})
}

// sortStringKeys sorts perm, the indices of map keys of string kind, by
// the keys' strings.
func sortStringKeys(keys []reflect.Value, perm []int) {
	sort.Sort(permByLess{keys, perm, func(a, b reflect.Value) bool { return a.String() < b.String() }})
}

// sortByNames sorts perm, the indices of map keys, by the keys' names, as
// sortKeysByName does. names keeps each key's name as returned, which the
// encoder writes; only the comparison uses the U+FFFD form.
func sortByNames(perm []int, names []string) {
	sortNames := make([]string, len(names))
	for i, n := range names {
		sortNames[i] = toValidUTF8(n)
	}
	sort.Sort(permByName{perm: perm, names: sortNames})
}

// permByLess sorts the indices of map keys by less of the keys, and
// permByName by the keys' names. Only the indices move, which, unlike
// moving reflect.Values or strings, holds no pointers for the garbage
// collector to track; and unlike sort.Slice, they need no reflect.Swapper.
type (
	permByLess struct {
		keys []reflect.Value
		perm []int
		less func(a, b reflect.Value) bool
	}
	permByName struct {
		perm  []int
		names []string
	}
)

func (s permByLess) Len() int           { return len(s.perm) }
func (s permByLess) Less(i, j int) bool { return s.less(s.keys[s.perm[i]], s.keys[s.perm[j]]) }
func (s permByLess) Swap(i, j int)      { s.perm[i], s.perm[j] = s.perm[j], s.perm[i] }

func (s permByName) Len() int           { return len(s.perm) }
func (s permByName) Less(i, j int) bool { return s.names[s.perm[i]] < s.names[s.perm[j]] }
func (s permByName) Swap(i, j int)      { s.perm[i], s.perm[j] = s.perm[j], s.perm[i] }

// toValidUTF8 replaces each invalid UTF-8 byte in s with U+FFFD, matching
// what the encoder writes. Unlike strings.ToValidUTF8, it replaces every
// invalid byte, not each run of them.
func toValidUTF8(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	b := make([]byte, 0, len(s)+8)
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			b = append(b, "\uFFFD"...)
		} else {
			b = append(b, s[i:i+size]...)
		}
		i += size
	}
	return string(b)
}

func isIntKind(k reflect.Kind) bool {
	switch k {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return true
	}
	return false
}

func isUintKind(k reflect.Kind) bool {
	switch k {
	case reflect.Uint, reflect.Uintptr, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return true
	}
	return false
}

func constructTextUnmarshalerDecodeFunc(t reflect.Type) decodeFunc {
	return func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return d.decodeTextUnmarshaler(b, p, t)
	}
}

// constructInlineValueEncodeFunc adapts encode, which takes the address of
// a value, to a pointer-shaped value passed as itself (an interface's data
// word, or a map value from reflect): it passes the address of p, a slot on
// its own stack. That slot is not a writable copy in the sense of
// writableCopy, even for a map value: a pointer-receiver IsZero that kept
// its receiver would keep a pointer into a dead frame. A struct in it
// makes its own heap copy instead, as encoding/json's copy is on the heap.
func constructInlineValueEncodeFunc(encode encodeFunc) encodeFunc {
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		e.flags &^= writableCopy
		return encode(e, b, noescape(unsafe.Pointer(&p)))
	}
}

// noescape hides a pointer from escape analysis.  noescape is
// the identity function but escape analysis doesn't think the
// output depends on the input. noescape is inlined and currently
// compiles down to zero instructions.
// USE CAREFULLY!
// This was copied from the runtime; see issues 23382 and 7921.
//
//go:nosplit
func noescape(p unsafe.Pointer) unsafe.Pointer {
	x := uintptr(p)
	return unsafe.Pointer(x)
}

func alignedSize(t reflect.Type) uintptr {
	a := t.Align()
	s := t.Size()
	return align(uintptr(a), s)
}

func align(align, size uintptr) uintptr {
	if align != 0 && (size%align) != 0 {
		size = ((size / align) + 1) * align
	}
	return size
}

// inlined reports whether an interface holding a value of type t holds the
// value itself in its data word, rather than a pointer to it: whether t is
// pointer-shaped. Such values reach the encoders as the value, not its
// address, and constructInlineValueEncodeFunc adapts them.
func inlined(t reflect.Type) bool {
	// The runtime's rule (pointers, maps, chans, funcs, and arrays of one
	// and structs of one such element, recursively) is asked rather than
	// restated: an interface holding the zero value of a pointer-shaped
	// type has a nil data word, and one holding any other type points to
	// memory. Restating it missed arrays, so [1]*T values crashed. An
	// interface type is never pointer-shaped (its values are two words),
	// but its zero value converts to a nil interface, so it is excluded.
	// So is every type that is not one word in size, before its zero
	// value, which could be gigabytes (*[1 << 31]byte), is made.
	if t.Kind() == reflect.Interface || t.Size() != unsafe.Sizeof(uintptr(0)) {
		return false
	}
	x := reflect.Zero(t).Interface()
	return (*iface)(unsafe.Pointer(&x)).ptr == nil
}

func emptyFuncOf(t reflect.Type) emptyFunc {
	switch t {
	case bytesType, rawMessageType:
		return func(p unsafe.Pointer) bool { return (*slice)(p).len == 0 }
	}

	switch t.Kind() {
	case reflect.Array:
		if t.Len() == 0 {
			return func(unsafe.Pointer) bool { return true }
		}

	case reflect.Map:
		return func(p unsafe.Pointer) bool { return reflect.NewAt(t, p).Elem().Len() == 0 }

	case reflect.Slice:
		return func(p unsafe.Pointer) bool { return (*slice)(p).len == 0 }

	case reflect.String:
		return func(p unsafe.Pointer) bool { return len(*(*string)(p)) == 0 }

	case reflect.Bool:
		return func(p unsafe.Pointer) bool { return !*(*bool)(p) }

	case reflect.Int, reflect.Uint:
		return func(p unsafe.Pointer) bool { return *(*uint)(p) == 0 }

	case reflect.Uintptr:
		return func(p unsafe.Pointer) bool { return *(*uintptr)(p) == 0 }

	case reflect.Int8, reflect.Uint8:
		return func(p unsafe.Pointer) bool { return *(*uint8)(p) == 0 }

	case reflect.Int16, reflect.Uint16:
		return func(p unsafe.Pointer) bool { return *(*uint16)(p) == 0 }

	case reflect.Int32, reflect.Uint32:
		return func(p unsafe.Pointer) bool { return *(*uint32)(p) == 0 }

	case reflect.Int64, reflect.Uint64:
		return func(p unsafe.Pointer) bool { return *(*uint64)(p) == 0 }

	case reflect.Float32:
		return func(p unsafe.Pointer) bool { return *(*float32)(p) == 0 }

	case reflect.Float64:
		return func(p unsafe.Pointer) bool { return *(*float64)(p) == 0 }

	case reflect.Pointer:
		return func(p unsafe.Pointer) bool { return *(*unsafe.Pointer)(p) == nil }

	case reflect.Interface:
		// Only a nil interface is empty: one holding a typed nil pointer or
		// map has a nil data word but is written as null (and a nil chan or
		// func is unsupported, as in encoding/json).
		return func(p unsafe.Pointer) bool { return (*iface)(p).typ == nil }
	}

	return func(unsafe.Pointer) bool { return false }
}

// isZeroer is implemented by types that report their own zero value, which
// the omitzero tag option consults.
type isZeroer interface {
	IsZero() bool
}

var isZeroerType = reflect.TypeOf((*isZeroer)(nil)).Elem()

// omitFuncOf returns a field's omission check. omitempty and omitzero share
// one check: the field is omitted when it is empty (omitempty), zero
// (omitzero), or either (both options). A field with neither option keeps
// its emptiness check, which is consulted only if fieldOmitEmpty is set.
func omitFuncOf(t reflect.Type, omitEmpty, omitZero bool) emptyFunc {
	switch {
	case omitEmpty && omitZero:
		// IsZero runs first, as in encoding/json, so a method that writes
		// to its receiver runs even when the value is empty.
		isEmpty, isZero := emptyFuncOf(t), zeroFuncOf(t)
		return func(p unsafe.Pointer) bool { return isZero(p) || isEmpty(p) }
	case omitZero:
		return zeroFuncOf(t)
	default:
		return emptyFuncOf(t)
	}
}

// constructWritableCopyEncodeFunc returns encode applied to a writable copy
// of the value, marked as such (writableCopy).
func constructWritableCopyEncodeFunc(t reflect.Type, encode encodeFunc) encodeFunc {
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		c := reflect.New(t)
		c.Elem().Set(reflect.NewAt(t, p).Elem())
		e.flags |= writableCopy
		return encode(e, b, c.UnsafePointer())
	}
}

// unexportedNamedFieldDropped reports whether an unexported embedded field
// of type t, given a JSON name, is dropped, in both directions. Such a field
// is a regular field, which encoding/json in Go 1.27 keeps only if it is a
// struct, or a pointer to one, that it never needs to call a method on:
// methods of an unexported field cannot be called. So it is dropped when
// its type has a marshaling or unmarshaling method, or IsZero under
// omitzero.
func unexportedNamedFieldDropped(t reflect.Type, omitZero bool) bool {
	if t.Kind() == reflect.Pointer && t.Name() == "" {
		t = t.Elem()
	}
	return t.Kind() != reflect.Struct ||
		hasMarshalingMethods(t) ||
		(omitZero && implementsAny(t, isZeroerType))
}

// containsZeroOnCopy reports whether encoding a value of type t, where it is
// not addressable, can call a pointer-receiver IsZero on memory held by
// value (in its fields and array elements, not behind pointers, slices, maps
// or interfaces): whether it has a field tagged omitzero whose type has
// IsZero only through a pointer receiver, and which the encoder writes. It
// may over-report, which costs only a copy, and may under-report, which
// costs a copy per struct (structType.encodeCopy) instead of one.
func containsZeroOnCopy(t reflect.Type, seen map[reflect.Type]bool) bool {
	if seen[t] {
		return false
	}
	seen[t] = true

	switch t.Kind() {
	case reflect.Array, reflect.Struct:
		if constructMethodEncodeFunc(t, false, false) != nil {
			return false // its marshaling method encodes it, not its fields
		}
	}

	switch t.Kind() {
	case reflect.Array:
		return t.Len() != 0 && containsZeroOnCopy(t.Elem(), seen)
	case reflect.Struct:
		for i := range t.NumField() {
			f := t.Field(i)
			tag := parseJSONTag(f.Tag.Get("json"))
			if tag.ignored {
				continue
			}
			tag.dropEmbedOptions()
			omitZero := tag.omitZero

			// As in appendStructFields: an embedded struct without a JSON
			// name (a Go embedded field, or one with the embed option) has
			// its fields promoted, and its own options ignored; an
			// unexported field is written only if embedded, and then only if
			// it is a struct, or, given a JSON name, if it is not dropped.
			ft := f.Type
			if ft.Kind() == reflect.Pointer && ft.Name() == "" {
				ft = ft.Elem()
			}
			promoted := (f.Anonymous || tag.embed) && !tag.hasName && ft.Kind() == reflect.Struct
			if !f.IsExported() {
				switch {
				case !f.Anonymous:
					continue
				case !tag.hasName:
					if !promoted {
						continue
					}
				case unexportedNamedFieldDropped(f.Type, omitZero):
					continue
				}
			}

			if !promoted && omitZero && hasPointerIsZero(f.Type) {
				return true
			}
			if containsZeroOnCopy(f.Type, seen) {
				return true
			}
		}
	}
	return false
}

// hasPointerIsZero reports whether t has IsZero only through a pointer
// receiver, which encoding/json calls on writable memory: the field itself
// when it is addressable, otherwise a copy of the value being encoded.
func hasPointerIsZero(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Pointer, reflect.Interface:
		return false
	}
	return !t.Implements(isZeroerType) && reflect.PointerTo(t).Implements(isZeroerType)
}

// zeroFuncOf returns the check behind the omitzero tag option, as in
// encoding/json: a field is zero if its type's IsZero method reports so, or,
// when the type has no such method, if it is the zero value of its type
// (reflect.Value.IsZero). The method is used whether it has a value or a
// pointer receiver; a nil pointer or interface counts as zero without
// calling it. A pointer-receiver IsZero is called on the field in place:
// when the field is not addressable, it is in a writable heap copy, made
// once for the value being encoded (containsZeroOnCopy), or else by the
// struct itself (fieldZeroOnCopy, structType.encodeCopy).
func zeroFuncOf(t reflect.Type) emptyFunc {
	switch {
	case t.Kind() == reflect.Interface && t.Implements(isZeroerType):
		return func(p unsafe.Pointer) bool {
			v := reflect.NewAt(t, p).Elem()
			if v.IsNil() || (v.Elem().Kind() == reflect.Pointer && v.Elem().IsNil()) {
				return true
			}
			z, _ := v.Interface().(isZeroer)
			return z.IsZero()
		}
	case t.Kind() == reflect.Pointer && t.Implements(isZeroerType):
		return func(p unsafe.Pointer) bool {
			v := reflect.NewAt(t, p).Elem()
			if v.IsNil() {
				return true
			}
			z, _ := v.Interface().(isZeroer)
			return z.IsZero()
		}
	case t.Implements(isZeroerType):
		// A value-receiver method is in *T's method set too; calling it
		// through *T copies the receiver without boxing it on the heap.
		return func(p unsafe.Pointer) bool {
			z, _ := reflect.NewAt(t, p).Interface().(isZeroer)
			return z.IsZero()
		}
	case reflect.PointerTo(t).Implements(isZeroerType):
		return func(p unsafe.Pointer) bool {
			z, _ := reflect.NewAt(t, p).Interface().(isZeroer)
			return z.IsZero()
		}
	}

	switch t.Kind() {
	case reflect.String:
		return func(p unsafe.Pointer) bool { return len(*(*string)(p)) == 0 }
	case reflect.Bool:
		return func(p unsafe.Pointer) bool { return !*(*bool)(p) }
	case reflect.Int, reflect.Uint:
		return func(p unsafe.Pointer) bool { return *(*uint)(p) == 0 }
	case reflect.Uintptr:
		return func(p unsafe.Pointer) bool { return *(*uintptr)(p) == 0 }
	case reflect.Int8, reflect.Uint8:
		return func(p unsafe.Pointer) bool { return *(*uint8)(p) == 0 }
	case reflect.Int16, reflect.Uint16:
		return func(p unsafe.Pointer) bool { return *(*uint16)(p) == 0 }
	case reflect.Int32, reflect.Uint32:
		return func(p unsafe.Pointer) bool { return *(*uint32)(p) == 0 }
	case reflect.Int64, reflect.Uint64:
		return func(p unsafe.Pointer) bool { return *(*uint64)(p) == 0 }
	case reflect.Float32:
		// -0 is zero and NaN is not, as in reflect.Value.IsZero.
		return func(p unsafe.Pointer) bool { return *(*float32)(p) == 0 }
	case reflect.Float64:
		return func(p unsafe.Pointer) bool { return *(*float64)(p) == 0 }
	case reflect.Pointer, reflect.Map, reflect.Chan, reflect.Func, reflect.UnsafePointer:
		return func(p unsafe.Pointer) bool { return *(*unsafe.Pointer)(p) == nil }
	case reflect.Slice:
		// A nil slice is zero; an empty, non-nil one is not.
		return func(p unsafe.Pointer) bool { return (*slice)(p).data == nil }
	case reflect.Interface:
		return func(p unsafe.Pointer) bool { return (*iface)(p).typ == nil }
	}

	// Structs, arrays and complex numbers: defer to reflect, whose
	// definition encoding/json uses.
	return func(p unsafe.Pointer) bool { return reflect.NewAt(t, p).Elem().IsZero() }
}

// iface mirrors the runtime layout of an interface value, so that a codec
// given the address of an interface can test it for nil without reflect.
type iface struct {
	typ unsafe.Pointer
	ptr unsafe.Pointer
}

// slice mirrors the runtime layout of a slice header, so that a codec given
// the address of a slice can read its length without reflect.
type slice struct {
	data unsafe.Pointer
	len  int
	cap  int
}

// structType is the cached description of a struct type that the struct
// encoders and decoder walk. constructStructType builds it once per Go
// type and addressability, including the fields promoted from embedded
// structs, and the codec for the type closes over it.
type structType struct {
	// fields lists the members to encode, in output order.
	fields []structField

	// fieldsIndex maps each JSON member name to its field, for the decoder's
	// exact-match lookup.
	fieldsIndex map[string]*structField

	// ficaseIndex maps each folded member name (appendFoldedName) to the
	// field, first in breadth-first order and not case:strict, that the
	// decoder falls back to when an exact match fails, as encoding/json
	// does.
	ficaseIndex map[string]*structField

	// typ is the Go struct type, used in error messages.
	typ reflect.Type

	// encodeCopy reports that the struct, reached where it is not
	// addressable, has a field whose pointer-receiver IsZero must run on
	// writable memory. As encoding/json does, the encoder both checks and
	// encodes a copy, so the method may write to its receiver and the output
	// reflects what it wrote. The copy is usually made once, for the whole
	// value being encoded (containsZeroOnCopy); the struct copies itself
	// only when it is not already in one (writableCopy).
	encodeCopy bool

	// fallback is the struct's catch-all field, if it has one (#103).
	fallback *structFallback

	// format names the struct's first field with a format option, if it
	// has one, which makes encoding and decoding it fail (#104).
	format *unsupportedFormat

	// encodeCheck reports that encodeCopy is set or format is not nil.
	encodeCheck bool

	// pending is set instead of the fields above when the entry stands for
	// a named slice, array, map or pointer type whose codec is being built;
	// see constructCodec.
	pending *codec
}

// indirect returns a codec that calls c's functions as they are when it is
// called, for a type whose codec refers to itself and so is not finished
// when the reference is made.
func (c *codec) indirect() codec {
	return codec{
		encode:     func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) { return c.encode(e, b, p) },
		decode:     func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) { return c.decode(d, b, p) },
		decodeNext: func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) { return c.decodeNext(d, b, p) },
	}
}

// structField is the per-field entry in a structType. It is computed once
// per struct type by constructStructType and cached, so the struct encoders
// and decoder can walk a value without consulting reflect: each field is
// reached by adding offset to the struct's address and handed to codec.
//
// Fields promoted from embedded structs appear here alongside the struct's
// own fields, already resolved for ambiguity and dominance as encoding/json
// specifies, and sorted into declaration order by index.
type structField struct {
	// codec encodes and decodes the field's value, given its address.
	codec codec

	// offset is the field's byte offset from the address of the enclosing
	// struct. For a field promoted through an embedded struct pointer
	// (fieldViaPointer), it is the offset of that pointer word instead, and
	// ptrOffset completes the path.
	offset uintptr

	// empty reports whether the field should be omitted: whether the value at
	// its address is empty (omitempty), zero (omitzero), or either (both). It
	// is consulted only when fieldOmitEmpty is set.
	empty emptyFunc

	// flags holds the per-field conditions the struct encoders test before
	// writing a field. They share one byte so that a field with neither set,
	// the common case, costs a single test in the encode loop.
	flags fieldFlags

	// caseStrict reports that the field is decoded only from a member with
	// exactly its name (the tag option case:strict), not in another case.
	caseStrict bool

	// ptrOffset applies to a fieldViaPointer field: the offset of the field
	// (or, for deeper chains, of the next pointer word) from the target of
	// the pointer that offset addresses.
	ptrOffset uintptr

	// json and html are the field's key as it is written to the output:
	// name quoted and escaped, without and with HTML escaping respectively.
	// They are precomputed so the encoders append them as-is. The colorized
	// walk uses them directly, since it colors the key and the punctuation
	// around it separately.
	json string
	html string

	// keyPlain and keyPlainHTML are the key with the punctuation that the
	// compact colorless encoder writes around it, `,"key":`, so a member's
	// prefix is one append; the first member skips the leading comma.
	// keyIndent and keyIndentHTML are the indented form, `"key": `, which
	// follows the newline and indentation the encoder writes itself.
	keyPlain      string
	keyPlainHTML  string
	keyIndent     string
	keyIndentHTML string

	// name is the JSON member name, from the json tag if present, otherwise
	// the Go field name. The decoder looks fields up by it.
	name string

	// typ and zero are the field's Go type and its zero value. Neither is
	// consulted by the encoder or decoder; they are retained from the
	// upstream implementation.
	typ  reflect.Type
	zero reflect.Value
}

// fieldFlags is the set of conditions in structField.flags.
type fieldFlags uint8

const (
	// fieldOmitEmpty marks a field whose check, empty, decides whether it is
	// written. It comes from the omitempty or omitzero tag options, and is
	// also synthesized for a field promoted through more than one level of
	// embedded struct pointers, whose inner pointer may be nil.
	fieldOmitEmpty fieldFlags = 1 << iota

	// fieldZeroOnCopy marks an omitzero field, in a struct that is not
	// addressable, whose type has IsZero only through a pointer receiver.
	// The struct's encoder then works on a writable copy (encodeCopy).
	fieldZeroOnCopy

	// fieldViaPointer marks a field promoted through an embedded struct
	// pointer. offset then addresses the outermost such pointer word in the
	// enclosing struct. The struct encoders skip the field when the pointer
	// is nil, as encoding/json does, and otherwise encode it at
	// target+ptrOffset. See issues #56 and #70.
	fieldViaPointer
)

// valueObject is an UnmarshalTypeError's Value for a JSON object, as
// encoding/json names it.
const valueObject = "object"

// unmarshalTypeError returns the error for v, a JSON value that can't be
// decoded into a t.
func unmarshalTypeError(v []byte, t reflect.Type) error {
	return &UnmarshalTypeError{Value: typeErrorValue(v, t), Type: t}
}

// unmarshalOverflow returns the error for v, a JSON number that a t can't
// hold.
func unmarshalOverflow(v []byte, t reflect.Type) error {
	return &UnmarshalTypeError{Value: "number " + string(v), Type: t}
}

// typeErrorValue returns the Value of an *UnmarshalTypeError for v, a JSON
// value that can't be decoded into a t, as encoding/json gives it: the
// kind of value, and for a number that a numeric type can't hold, the
// number too.
func typeErrorValue(v []byte, t reflect.Type) string {
	if len(v) == 0 {
		return ""
	}
	switch c := v[0]; c {
	case '"':
		return valueString
	case '{':
		return valueObject
	case '[':
		return "array"
	case 't', 'f':
		return "bool"
	case 'n':
		return literalNull
	}
	if t != nil {
		if k := t.Kind(); isIntKind(k) || isUintKind(k) || k == reflect.Float32 || k == reflect.Float64 {
			return "number " + string(v)
		}
	}
	return "number"
}

func unexpectedEOF(b []byte) error {
	return syntaxError(b, "unexpected end of JSON input")
}

func syntaxError(b []byte, msg string, args ...interface{}) error {
	e := new(SyntaxError)
	s := "json: " + fmt.Sprintf(msg, args...) + ": " + prefix(b)
	p := unsafe.Pointer(e)
	// Hack to set the unexported `msg` field.
	*(*string)(p) = s
	return e
}

// unsupportedFormat names a field with json/v2's format option: field, of
// the struct type typ. Go 1.27's encoding/json supports the option only
// through json/v2's API, and through the old API fails to encode or decode
// a struct that has such a field, or inlines one, with the errors below.
// (With GOEXPERIMENT=nojsonv2 it ignores the option; jsoncolor follows the
// default, #98.)
type unsupportedFormat struct {
	typ   reflect.Type
	field string
}

func (u *unsupportedFormat) msg() string {
	return "Go struct field " + u.field + " has unsupported `format` tag option"
}

// marshalError returns the error for encoding the struct.
func (u *unsupportedFormat) marshalError() error {
	return &UnsupportedValueError{Str: u.msg()}
}

// unmarshalError returns the error for decoding a JSON object into the
// struct: an *UnmarshalTypeError giving the reason (see jsonv2.go and
// nojsonv2.go). It is a new error each time, since decodeStruct adds to it
// the name of the member being decoded.
func (u *unsupportedFormat) unmarshalError() error {
	return unmarshalTypeErrorWithReason(&UnmarshalTypeError{Value: valueObject, Type: u.typ}, u.msg())
}

// inputError returns the error for b, a JSON value that can't be decoded
// into a t, with the input after it. The value is parsed at d's depth.
func (d decoder) inputError(b []byte, t reflect.Type) ([]byte, error) {
	return inputErrorAt(b, t, d.depth())
}

// inputErrorAt is inputError for a value depth objects and arrays deep.
func inputErrorAt(b []byte, t reflect.Type, depth int) ([]byte, error) {
	if len(b) == 0 {
		return nil, unexpectedEOF(b)
	}
	_, r, err := parseValueAt(b, depth)
	if err != nil {
		return r, err
	}
	return r, unmarshalTypeError(b[:len(b)-len(r)], t)
}

func objectKeyError(b []byte, err error) ([]byte, error) {
	if len(b) == 0 {
		return nil, unexpectedEOF(b)
	}
	var e *UnmarshalTypeError
	if errors.As(err, &e) {
		err = syntaxError(b, "invalid character '%c' looking for beginning of object key", b[0])
	}
	return b, err
}

func prefix(b []byte) string {
	if len(b) < 32 {
		return string(b)
	}
	return string(b[:32]) + "..."
}

func intStringsAreSorted(i0, i1 int64) bool {
	var b0, b1 [32]byte
	return string(strconv.AppendInt(b0[:0], i0, 10)) < string(strconv.AppendInt(b1[:0], i1, 10))
}

func uintStringsAreSorted(u0, u1 uint64) bool {
	var b0, b1 [32]byte
	return string(strconv.AppendUint(b0[:0], u0, 10)) < string(strconv.AppendUint(b1[:0], u1, 10))
}

//go:nosplit
func stringToBytes(s string) []byte {
	return unsafe.Slice(unsafe.StringData(s), len(s))
}

var (
	nullType = reflect.TypeOf(nil)
	boolType = reflect.TypeOf(false)

	intType   = reflect.TypeOf(int(0))
	int8Type  = reflect.TypeOf(int8(0))
	int16Type = reflect.TypeOf(int16(0))
	int32Type = reflect.TypeOf(int32(0))
	int64Type = reflect.TypeOf(int64(0))

	uintType    = reflect.TypeOf(uint(0))
	uint8Type   = reflect.TypeOf(uint8(0))
	uint16Type  = reflect.TypeOf(uint16(0))
	uint32Type  = reflect.TypeOf(uint32(0))
	uint64Type  = reflect.TypeOf(uint64(0))
	uintptrType = reflect.TypeOf(uintptr(0))

	float32Type = reflect.TypeOf(float32(0))
	float64Type = reflect.TypeOf(float64(0))

	numberType     = reflect.TypeOf(json.Number(""))
	stringType     = reflect.TypeOf("")
	stringsType    = reflect.TypeOf([]string(nil))
	bytesType      = reflect.TypeOf(([]byte)(nil))
	durationType   = reflect.TypeOf(time.Duration(0))
	timeType       = reflect.TypeOf(time.Time{})
	rawMessageType = reflect.TypeOf(RawMessage(nil))

	numberPtrType     = reflect.PointerTo(numberType)
	durationPtrType   = reflect.PointerTo(durationType)
	timePtrType       = reflect.PointerTo(timeType)
	rawMessagePtrType = reflect.PointerTo(rawMessageType)

	sliceInterfaceType      = reflect.TypeOf(([]interface{})(nil))
	mapStringInterfaceType  = reflect.TypeOf((map[string]interface{})(nil))
	mapStringRawMessageType = reflect.TypeOf((map[string]RawMessage)(nil))

	interfaceType       = reflect.TypeOf((*interface{})(nil)).Elem()
	jsonMarshalerType   = reflect.TypeOf((*Marshaler)(nil)).Elem()
	jsonUnmarshalerType = reflect.TypeOf((*Unmarshaler)(nil)).Elem()
	textMarshalerType   = reflect.TypeOf((*encoding.TextMarshaler)(nil)).Elem()
	textAppenderType    = reflect.TypeOf((*encoding.TextAppender)(nil)).Elem()
	textUnmarshalerType = reflect.TypeOf((*encoding.TextUnmarshaler)(nil)).Elem()
)

// structFallback is a struct's catch-all field: a map with string keys, or
// a RawMessage, tagged with json/v2's embed option and no name (#103). As
// in Go 1.27's encoding/json, its members are written after the struct's
// other fields, as members of the struct's own object, and a member that
// matches no field is decoded into it. A struct has at most one, chosen as
// json/v2's makeStructFields chooses it (see structFieldCandidates).
type structFallback struct {
	// path lists the structs embedded on the way to the field, outermost
	// first, and offset is the field's offset in the last of them.
	path   []embedStep
	offset uintptr

	// ptr reports that the field is an unnamed pointer to typ.
	ptr bool

	// typ is the map type, or RawMessage.
	typ reflect.Type
	raw bool

	// For a map: its key and value types, and the value's codecs: for
	// encoding, as a map value, which is not addressable, and for
	// decoding, into an addressable value.
	keyType, elemType reflect.Type
	encodeElem        encodeFunc
	decodeElem        decodeFunc
	// keySlice and elemSlice are the types of slices of keys and values,
	// which encoding reads entries into (see mapIter).
	keySlice, elemSlice reflect.Type
}

// isFallbackType reports whether t, the type of a field tagged with the
// embed option and no name, less an unnamed pointer, makes the field a
// catch-all: a RawMessage, or a map whose keys are of string kind and have
// no marshaling methods.
func isFallbackType(t reflect.Type) bool {
	return t == rawMessageType ||
		t.Kind() == reflect.Map && t.Key().Kind() == reflect.String && !hasMarshalingMethods(t.Key())
}

func newStructFallback(c *fieldCandidate, seen structTypeCache) *structFallback {
	t := c.field.Type
	fb := &structFallback{path: c.path, offset: c.field.Offset}
	if t.Kind() == reflect.Pointer && t.Name() == "" {
		fb.ptr, t = true, t.Elem()
	}
	fb.typ = t
	if t == rawMessageType {
		fb.raw = true
		return fb
	}
	fb.keyType, fb.elemType = t.Key(), t.Elem()
	fb.keySlice, fb.elemSlice = reflect.SliceOf(fb.keyType), reflect.SliceOf(fb.elemType)
	fb.encodeElem = constructCodec(fb.elemType, seen, false).encode
	fb.decodeElem = constructCodec(fb.elemType, seen, true).decode
	return fb
}

// locate returns the address of the map or RawMessage in the struct at p,
// or nil if a pointer on the way to it is nil.
func (fb *structFallback) locate(p unsafe.Pointer) unsafe.Pointer {
	for _, step := range fb.path {
		p = unsafe.Add(p, step.offset)
		if step.pointer {
			if p = *(*unsafe.Pointer)(p); p == nil {
				return nil
			}
		}
	}
	p = unsafe.Add(p, fb.offset)
	if fb.ptr {
		p = *(*unsafe.Pointer)(p)
	}
	return p
}

// locateAlloc is locate for decoding: it allocates the structs and the
// map or RawMessage that nil pointers on the way to it point to.
func (fb *structFallback) locateAlloc(p unsafe.Pointer) (unsafe.Pointer, error) {
	for _, step := range fb.path {
		p = unsafe.Add(p, step.offset)
		if step.pointer {
			q := *(*unsafe.Pointer)(p)
			if q == nil {
				if step.unexported {
					return nil, errEmbeddedPointer
				}
				q = reflect.New(step.typ).UnsafePointer()
				*(*unsafe.Pointer)(p) = q
			}
			p = q
		}
	}
	p = unsafe.Add(p, fb.offset)
	if fb.ptr {
		q := *(*unsafe.Pointer)(p)
		if q == nil {
			q = reflect.New(fb.typ).UnsafePointer()
			*(*unsafe.Pointer)(p) = q
		}
		p = q
	}
	return p, nil
}

// appendFallbackMembers appends the members of fb, the catch-all field of
// the struct at p, after the n members the struct encoder has written, and
// returns the new count. ind reports that the output is indented, at the
// struct's members' depth.
func (e encoder) appendFallbackMembers(b []byte, p unsafe.Pointer, fb *structFallback, n int, ind bool) ([]byte, int, error) {
	q := fb.locate(p)
	if q == nil {
		return b, n, nil
	}
	if fb.raw {
		return e.appendRawFallbackMembers(b, *(*RawMessage)(q), n, ind)
	}

	m := reflect.NewAt(fb.typ, q).Elem()
	if m.Len() == 0 {
		return b, n, nil
	}
	// The entries are read as a map's are (see mapIter), sorted by key for
	// SortMapKeys, as the keys are strings. Each value is copied into v,
	// writable heap memory, as a map's value is. As in encoding/json, v is
	// reused for every member.
	var mi mapIter
	_ = mi.init(e, m, mapKeyEncoding{
		sort: sortStringKeys,
		keys: fb.keySlice,
		vals: fb.elemSlice,
	}) // only naming a key fails, and these are written as strings
	ev := e
	ev.flags |= writableCopy
	v := reflect.New(fb.elemType)
	for {
		if ok, _ := mi.next(); !ok {
			break
		}
		key := mi.key.String()
		b = e.appendFallbackMemberKey(b, n, ind, key)
		v.Elem().Set(mi.val)
		var err error
		if b, err = fb.encodeElem(ev, b, v.UnsafePointer()); err != nil {
			return b, n, withPath(err, key)
		}
		n++
	}
	return b, n, nil
}

// appendFallbackMemberKey appends what precedes the value of a member after
// n others: a comma, the newline and indentation if ind, the key and the
// colon.
func (e encoder) appendFallbackMemberKey(b []byte, n int, ind bool, key string) []byte {
	if n != 0 {
		b = e.clrs.appendPunc(b, ',')
	}
	if ind {
		b = append(b, '\n')
		b = e.indentr.appendIndentFast(b)
	}
	b = e.appendKey(b, key)
	b = e.clrs.appendPunc(b, ':')
	if ind {
		b = append(b, ' ')
	}
	return b
}

// appendRawFallbackMembers appends the members of r, a RawMessage catch-all
// field, which must be empty or hold a JSON object. As in encoding/json,
// each member is written compactly, keeping the escapes in its name, and
// duplicate names are kept.
func (e encoder) appendRawFallbackMembers(b, r []byte, n int, ind bool) ([]byte, int, error) {
	if len(r) == 0 {
		return b, n, nil
	}
	fail := func(msg string) ([]byte, int, error) {
		// encoding/json leaves Value unset.
		return b, n, &UnsupportedValueError{Str: msg}
	}
	s := trimJSONSpace(r)
	if len(s) == 0 || s[0] != '{' {
		// encoding/json reads the first token before it checks that it
		// opens an object, so an invalid one gets jsontext's error.
		if err := e.rawFallbackError(b, r, n); err != nil {
			return b, n, err
		}
		if len(s) == 0 {
			return fail("unexpected EOF")
		}
		return fail("embedded raw value must be a JSON object")
	}
	// Checked by a scan that stops at the depth limit, so that output nested
	// too deeply cannot overflow the stack while it is parsed below. The
	// check is made even with TrustRawMessage: the members are parsed to be
	// written, so r cannot be written as it is, unchecked. The
	// struct's own object, already counted in e.depth(), takes the place of
	// r's, which the scan counts too, so it is allowed one more level.
	if serr := scanJSON(s, maxDepth-e.depth()+1); serr != nil {
		if err := e.rawFallbackError(b, r, n); err != nil {
			return b, n, err
		}
		return fail(serr.syntaxError().Error())
	}

	s = skipSpaces(s[1:])
	for len(s) != 0 && s[0] != '}' {
		name, rest, err := parseString(s)
		if err != nil {
			return b, n, err
		}
		s = skipSpaces(skipSpaces(rest)[1:]) // the colon
		val, rest, err := parseValue(s)
		if err != nil {
			return b, n, err
		}
		s = skipSpaces(rest)
		if len(s) != 0 && s[0] == ',' {
			s = skipSpaces(s[1:])
		}

		if n != 0 {
			b = e.clrs.appendPunc(b, ',')
		}
		if ind {
			b = append(b, '\n')
			b = e.indentr.appendIndentFast(b)
		}
		html := e.flags&EscapeHTML != 0
		if e.clrs != nil && len(e.clrs.Key) != 0 {
			b = append(b, e.clrs.Key...)
			b = appendStringToken(b, name, html)
			b = append(b, ansiReset...)
		} else {
			b = appendStringToken(b, name, html)
		}
		b = e.clrs.appendPunc(b, ':')
		if ind {
			b = append(b, ' ')
		}
		if b, err = e.appendRawMessageTokens(b, val); err != nil {
			return b, n, err
		}
		n++
	}
	return b, n, nil
}

// decodeFallbackMember decodes the value at the start of b, of the member
// named name (quoted, as in the input: quoted), which matches no field of
// the struct at p, into fb, its catch-all field. As in encoding/json, a nil
// map is made, a value already in the map under the name is decoded into,
// and a RawMessage gains the member as it is in the input.
func (d decoder) decodeFallbackMember(b []byte, p unsafe.Pointer, fb *structFallback, name, quoted []byte) ([]byte, error) {
	q, err := fb.locateAlloc(p)
	if err != nil {
		// The value is skipped (see decodeEmbeddedStructPointer).
		_, r, perr := d.parseValue(b)
		if perr != nil {
			return r, perr
		}
		return r, err
	}

	if fb.raw {
		val, rest, perr := d.parseValue(b)
		if perr != nil {
			return b, perr
		}
		// As in encoding/json, the object is reopened and the member
		// appended in place, so that the buffer grows as append grows it,
		// across the members of the struct.
		r := (*RawMessage)(q)
		t := *r
		if len(t) == 0 {
			t = append(t, '{')
		} else {
			// Only trailing space is trimmed, as in encoding/json.
			t = trimRightJSONSpace(t)
			if len(t) == 0 || t[len(t)-1] != '}' {
				return rest, rawFallbackNotObjectError()
			}
			// What precedes the brace is not checked, as in encoding/json.
			t = trimRightJSONSpace(t[:len(t)-1])
			if len(t) == 0 || t[len(t)-1] != ',' && t[len(t)-1] != '{' {
				t = append(t, ',')
			}
		}
		t = append(t, quoted...)
		t = append(t, ':')
		t = append(t, val...)
		t = append(t, '}')
		*r = t
		return rest, nil
	}

	m := reflect.NewAt(fb.typ, q).Elem()
	if m.IsNil() {
		m.Set(reflect.MakeMap(fb.typ))
	}
	mk := reflect.ValueOf(string(name)).Convert(fb.keyType)
	mv := reflect.New(fb.elemType)
	if old := m.MapIndex(mk); old.IsValid() {
		mv.Elem().Set(old)
	}
	b, err = fb.decodeElem(d, b, mv.UnsafePointer())
	m.SetMapIndex(mk, mv.Elem())
	return b, err
}

func trimRightJSONSpace(b []byte) []byte {
	for len(b) > 0 && (b[len(b)-1] == ' ' || b[len(b)-1] == '\t' || b[len(b)-1] == '\n' || b[len(b)-1] == '\r') {
		b = b[:len(b)-1]
	}
	return b
}

// rawFallbackNotObjectError returns the error for decoding a member into a
// RawMessage catch-all field that holds something other than a JSON object.
// (Go 1.27.5's encoding/json panics there instead.) It is a new error each
// time, since decodeStruct adds the member's name to it.
func rawFallbackNotObjectError() error {
	return &UnmarshalTypeError{Value: valueObject, Type: rawMessageType}
}

func extendSlice(t reflect.Type, s *slice, n int) slice {
	arrayType := reflect.ArrayOf(n, t.Elem())
	arrayData := reflect.New(arrayType)
	reflect.Copy(arrayData.Elem(), reflect.NewAt(t, unsafe.Pointer(s)).Elem())
	return slice{
		data: unsafe.Pointer(arrayData.Pointer()),
		len:  s.len,
		cap:  n,
	}
}
