package jsoncolor

import (
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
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

// decoder carries the per-call state of a decode walk, which is just the
// ParseFlags in effect. It is passed by value to every decodeFunc.
type decoder struct{ flags ParseFlags }

// encodeFunc appends the JSON encoding of the value at p to b and returns
// the extended buffer. decodeFunc parses a value from b into the memory at
// p and returns the unconsumed remainder. In both, p addresses a value of
// the Go type the function was constructed for; the caller guarantees the
// type, so the functions read and write through p without checks.
type (
	encodeFunc func(encoder, []byte, unsafe.Pointer) ([]byte, error)
	decodeFunc func(decoder, []byte, unsafe.Pointer) ([]byte, error)
)

// emptyFunc reports whether the value at p is empty for the purposes of the
// omitempty tag; emptyFuncOf builds one per type. sortFunc orders a slice of
// map keys in place for SortMapKeys; constructMapCodec picks one by key type.
type (
	emptyFunc func(unsafe.Pointer) bool
	sortFunc  func([]reflect.Value)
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
	c := constructCodec(t, map[reflect.Type]*structType{}, t.Kind() == reflect.Pointer)

	if inlined(t) {
		c.encode = constructInlineValueEncodeFunc(c.encode)
	}

	cacheStore(t, c, cache)
	return c
}

// beginNamedCodec is called by constructCodec before it builds the codec of
// t, for canAddr.
//
// A named slice, array, map or pointer type can refer to itself (type Tree
// map[string]Tree), as a struct can. Building its codec recursed without
// end, which overflowed the stack. Like a struct (see constructStructType),
// it is registered in seen while its codec is built, and a reference back
// to it gets a codec that calls the one being built, once that is done.
// The entry is removed afterwards, so that only a recursive reference pays
// for the indirection.
//
// For a reference back to such a type, beginNamedCodec returns back, the
// codec being built. Otherwise, for such a type, it registers it, and
// returns done, which constructCodec calls with the codec it built.
func beginNamedCodec(t reflect.Type, seen map[reflect.Type]*structType, canAddr bool) (back *codec, done func(codec)) {
	if seen == nil || t.Name() == "" {
		return nil, nil
	}
	switch t.Kind() { //nolint:exhaustive // the kinds that can recurse other than structs
	case reflect.Slice, reflect.Array, reflect.Map, reflect.Pointer:
	default:
		return nil, nil
	}

	i := 0
	if canAddr {
		i = 1
	}
	st := seen[t]
	if st != nil && st.pending[i] != nil {
		return st.pending[i], nil
	}
	if st == nil {
		st = &structType{typ: t}
		seen[t] = st
	}
	pending := new(codec)
	st.pending[i] = pending
	return nil, func(c codec) {
		*pending = c
		if st.pending[i] = nil; st.pending[1-i] == nil {
			delete(seen, t)
		}
	}
}

func constructCodec(t reflect.Type, seen map[reflect.Type]*structType, canAddr bool) (c codec) {
	if back, done := beginNamedCodec(t, seen, canAddr); back != nil {
		return back.indirect()
	} else if done != nil {
		defer func() { done(c) }()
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
		c = codec{encode: encoder.encodeFloat32, decode: decoder.decodeFloat32}

	case reflect.Float64:
		c = codec{encode: encoder.encodeFloat64, decode: decoder.decodeFloat64}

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

	case reflect.Struct:
		c = constructStructCodec(t, seen, canAddr)

	case reflect.Pointer:
		c = constructPointerCodec(t, seen)

	default:
		c = constructUnsupportedTypeCodec(t)
	}

	p := reflect.PointerTo(t)

	if canAddr {
		switch {
		case p.Implements(jsonMarshalerType):
			c.encode = constructJSONMarshalerEncodeFunc(t, true)
		case p.Implements(textMarshalerType):
			c.encode = constructTextMarshalerEncodeFunc(t, true)
		}
	}

	switch {
	case t.Implements(jsonMarshalerType):
		c.encode = constructJSONMarshalerEncodeFunc(t, false)
	case t.Implements(textMarshalerType):
		c.encode = constructTextMarshalerEncodeFunc(t, false)
	}

	switch {
	case p.Implements(jsonUnmarshalerType):
		c.decode = constructJSONUnmarshalerDecodeFunc(t, true)
	case p.Implements(textUnmarshalerType):
		c.decode = constructTextUnmarshalerDecodeFunc(t, true)
	}

	return c
}

func constructStringCodec(t reflect.Type, seen map[reflect.Type]*structType, canAddr bool) codec {
	c := constructCodec(t, seen, canAddr)
	return codec{
		encode: constructStringEncodeFunc(c.encode),
		decode: constructStringDecodeFunc(c.decode),
	}
}

func constructStringEncodeFunc(encode encodeFunc) encodeFunc {
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return e.encodeToString(b, p, encode)
	}
}

func constructStringDecodeFunc(decode decodeFunc) decodeFunc {
	return func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return d.decodeFromString(b, p, decode)
	}
}

func constructStringToIntDecodeFunc(t reflect.Type, decode decodeFunc) decodeFunc {
	return func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return d.decodeFromStringToInt(b, p, t, decode)
	}
}

func constructArrayCodec(t reflect.Type, seen map[reflect.Type]*structType, canAddr bool) codec {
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

func constructSliceCodec(t reflect.Type, seen map[reflect.Type]*structType) codec {
	e := t.Elem()
	s := alignedSize(e)

	if e.Kind() == reflect.Uint8 {
		// Go 1.7+ behavior: slices of byte types (and aliases) may override the
		// default encoding and decoding behaviors by implementing marshaler and
		// unmarshaler interfaces.
		p := reflect.PointerTo(e)
		c := codec{}

		switch {
		case e.Implements(jsonMarshalerType):
			c.encode = constructJSONMarshalerEncodeFunc(e, false)
		case e.Implements(textMarshalerType):
			c.encode = constructTextMarshalerEncodeFunc(e, false)
		case p.Implements(jsonMarshalerType):
			c.encode = constructJSONMarshalerEncodeFunc(e, true)
		case p.Implements(textMarshalerType):
			c.encode = constructTextMarshalerEncodeFunc(e, true)
		}

		// The methods are called through a pointer to the element, as in
		// constructCodec, whose method set includes the value-receiver
		// methods too. Calling those with pointer false, which means that
		// the element is itself a pointer, panicked (#119).
		switch {
		case p.Implements(jsonUnmarshalerType):
			c.decode = constructJSONUnmarshalerDecodeFunc(e, true)
		case p.Implements(textUnmarshalerType):
			c.decode = constructTextUnmarshalerDecodeFunc(e, true)
		}

		if c.encode != nil {
			c.encode = constructSliceEncodeFunc(s, t, c.encode)
		} else {
			c.encode = encoder.encodeBytes
		}

		if c.decode != nil {
			c.decode = constructSliceDecodeFunc(s, t, c.decode)
		} else {
			c.decode = decoder.decodeBytes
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

func constructMapCodec(t reflect.Type, seen map[reflect.Type]*structType) codec {
	var sortKeys sortFunc
	var unequal bool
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
	// reflect (see mapstring.go). Decoding still uses the generic path built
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

	// A key is encoded with its MarshalText method, and decoded with its
	// UnmarshalText method, if its type has it; otherwise as its kind is.
	// Each direction is chosen on its own: a key type with only one of the
	// methods once used it for both, and a nil method crashed the other.
	var kindCodec codec
	var kindSort sortFunc
	switch k.Kind() { //nolint:exhaustive // other kinds are only text keys
	case reflect.String:
		kindCodec = codec{encode: encoder.encodeKey, decode: decoder.decodeString}
		kindSort = func(keys []reflect.Value) {
			sort.Slice(keys, func(i, j int) bool { return keys[i].String() < keys[j].String() })
		}

	case reflect.Int,
		reflect.Int8,
		reflect.Int16,
		reflect.Int32,
		reflect.Int64:
		kindCodec = constructStringCodec(k, seen, false)
		kindSort = func(keys []reflect.Value) {
			sort.Slice(keys, func(i, j int) bool { return intStringsAreSorted(keys[i].Int(), keys[j].Int()) })
		}

	case reflect.Uint,
		reflect.Uintptr,
		reflect.Uint8,
		reflect.Uint16,
		reflect.Uint32,
		reflect.Uint64:
		kindCodec = constructStringCodec(k, seen, false)
		kindSort = func(keys []reflect.Value) {
			sort.Slice(keys, func(i, j int) bool { return uintStringsAreSorted(keys[i].Uint(), keys[j].Uint()) })
		}
	}

	marshals := k.Implements(textMarshalerType)
	unmarshals := reflect.PointerTo(k).Implements(textUnmarshalerType)
	if !marshals && !unmarshals && kindCodec.encode == nil {
		return constructUnsupportedTypeCodec(t)
	}

	switch {
	case marshals:
		kc.encode = constructTextMarshalerEncodeFunc(k, false)
		if inlined(k) {
			// The key reaches encodeKey as its reflect.Value's data word,
			// which for a pointer-shaped key is the key itself, not its
			// address, as for a map value (see below).
			kc.encode = constructInlineKeyEncodeFunc(k, kc.encode)
		}

		sortKeys = func(keys []reflect.Value) {
			sort.Slice(keys, func(i, j int) bool { return textKeyLess(keys[i], keys[j]) })
		}
		// Only a key with MarshalText may be unequal: the kinds without it
		// are strings and integers.
		unequal = mayBeUnequal(k)
	case kindCodec.encode != nil:
		kc.encode, sortKeys = kindCodec.encode, kindSort
	default:
		// Only UnmarshalText, on a key of a kind without an encoding of its
		// own. As in v0.10.1, an empty map is written; one with members,
		// which crashed, fails as a map of such a key type without methods
		// does.
		kc.encode = constructUnsupportedTypeEncodeFunc(k)
		encode = constructMembersUnsupportedEncodeFunc(t, constructMapEncodeFunc(t, kc.encode, vc.encode, nil, false))
	}

	var decode decodeFunc
	switch {
	case unmarshals:
		kc.decode = constructTextUnmarshalerDecodeFunc(k, true)
	case kindCodec.decode != nil:
		kc.decode = kindCodec.decode
	default:
		// Only MarshalText, on a key of a kind without a decoding of its
		// own, such as a pointer. As in v0.10.1, an empty object decodes;
		// one with members, which crashed, fails as for a map of such a key
		// type without methods.
		kc.decode = constructUnsupportedTypeDecodeFunc(k)
		decode = constructMembersUnsupportedDecodeFunc(t, constructMapDecodeFunc(t, kc.decode, vc.decode))
	}

	if inlined(v) {
		vc.encode = constructInlineValueEncodeFunc(vc.encode)
	}

	if encode == nil {
		encode = constructMapEncodeFunc(t, kc.encode, vc.encode, sortKeys, unequal)
	}
	if decode == nil {
		decode = constructMapDecodeFunc(t, kc.decode, vc.decode)
	}

	return codec{encode: encode, decode: decode}
}

// constructMembersUnsupportedEncodeFunc returns the encodeFunc for the map
// type t, whose keys can't be encoded: one that encodes a nil or empty map
// with encode, and fails for one with members as for an unsupported type.
func constructMembersUnsupportedEncodeFunc(t reflect.Type, encode encodeFunc) encodeFunc {
	unsupported := constructUnsupportedTypeEncodeFunc(t)
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		if reflect.NewAt(t, p).Elem().Len() != 0 {
			return unsupported(e, b, p)
		}
		return encode(e, b, p)
	}
}

// constructMembersUnsupportedDecodeFunc returns the decodeFunc for the map
// type t, whose keys can't be decoded: one that decodes any input with
// decode but an object with members, for which it fails as for an
// unsupported type.
func constructMembersUnsupportedDecodeFunc(t reflect.Type, decode decodeFunc) decodeFunc {
	unsupported := constructUnsupportedTypeDecodeFunc(t)
	return func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		if len(b) != 0 && b[0] == '{' {
			if r := skipSpaces(b[1:]); len(r) != 0 && r[0] != '}' {
				return unsupported(d, b, p)
			}
		}
		return decode(d, b, p)
	}
}

// constructMapEncodeFunc returns the encodeFunc for the map type t. If
// unequal, its keys, which have MarshalText, may not be equal to
// themselves (see mayBeUnequal), and are sorted by their names
// (textKeyLess), not with sortKeys (see encodeMapUnequal).
func constructMapEncodeFunc(t reflect.Type, encodeKey, encodeValue encodeFunc, sortKeys sortFunc, unequal bool) encodeFunc {
	if unequal {
		return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
			return e.encodeMapUnequal(b, p, t, encodeKey, encodeValue)
		}
	}
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return e.encodeMap(b, p, t, encodeKey, encodeValue, sortKeys)
	}
}

// mayBeUnequal reports whether a value of type t may not be equal to
// itself: whether it is, holds or may hold a float or a complex number,
// any of which may be NaN. A map's value can't be looked up by such a key.
func mayBeUnequal(t reflect.Type) bool {
	switch t.Kind() { //nolint:exhaustive // the other kinds are equal to themselves
	case reflect.Float32, reflect.Float64, reflect.Complex64, reflect.Complex128, reflect.Interface:
		return true
	case reflect.Array:
		return mayBeUnequal(t.Elem())
	case reflect.Struct:
		for i := range t.NumField() {
			if mayBeUnequal(t.Field(i).Type) {
				return true
			}
		}
	}
	return false
}

func constructMapDecodeFunc(t reflect.Type, decodeKey, decodeValue decodeFunc) decodeFunc {
	kt := t.Key()
	vt := t.Elem()
	kz := reflect.Zero(kt)
	vz := reflect.Zero(vt)
	return func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return d.decodeMap(b, p, t, kt, vt, kz, vz, decodeKey, decodeValue)
	}
}

func constructStructCodec(t reflect.Type, seen map[reflect.Type]*structType, canAddr bool) codec {
	st := constructStructType(t, seen, canAddr)
	return codec{
		encode: constructStructEncodeFunc(st),
		decode: constructStructDecodeFunc(st),
	}
}

func constructStructType(t reflect.Type, seen map[reflect.Type]*structType, canAddr bool) *structType {
	// Used for preventing infinite recursion on types that have pointers to
	// themselves.
	st := seen[t]

	if st == nil {
		st = &structType{
			fields:      make([]structField, 0, t.NumField()),
			fieldsIndex: make(map[string]*structField),
			ficaseIndex: make(map[string]*structField),
			typ:         t,
		}

		seen[t] = st
		st.fields = appendStructFields(st.fields, t, 0, seen, canAddr)

		for i := range st.fields {
			f := &st.fields[i]
			s := strings.ToLower(f.name)
			st.fieldsIndex[f.name] = f
			// When there is ambiguity because multiple fields have the same
			// case-insensitive representation, the first field must win.
			if _, exists := st.ficaseIndex[s]; !exists {
				st.ficaseIndex[s] = f
			}
		}
	}

	return st
}

func constructStructEncodeFunc(st *structType) encodeFunc {
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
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

// embeddedField is a candidate for promotion: one field of a struct that is
// embedded, by value or by pointer, in the struct type being constructed.
// appendStructFields collects these for every embedded struct, resolves
// which of them encoding/json would promote, and copies the survivors into
// the outer struct's field list as structField entries.
type embeddedField struct {
	// index is the ordering key the promoted field will carry: the
	// embedding field's index in the high 32 bits and the field's own index
	// within the embedded struct in the low 32 bits.
	index int

	// offset is the byte offset of the embedding field from the address of
	// the outer struct: the start of the embedded struct when embedded by
	// value, or of the pointer word when embedded by pointer.
	offset uintptr

	// pointer reports that the struct is embedded by pointer.
	pointer bool

	// unexported reports that the embedding field is unexported. Decoding
	// cannot allocate through such a pointer when it is nil.
	unexported bool

	// subtype is the embedded struct's own structType, and subfield the
	// entry in it that is being considered for promotion.
	subtype  *structType
	subfield *structField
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
// is wrapped in two cases: a field tagged omitempty must be tested through
// the pointer (#59), and a field that is not omitempty but is itself promoted
// through a further embedded pointer needs a check that the inner pointer is
// non-nil, since the encoders read only the outermost pointer word, so that
// check becomes a synthesized omitempty. The inner dereference that such a
// field needed moves into an encode wrapper. Each level wraps the function
// from the level below, so deeper chains compose.
func promoteThroughPointer(embfield embeddedField, subfield structField) structField {
	typ, unexported := embfield.subtype.typ, embfield.unexported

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
	subfield.offset = embfield.offset
	return subfield
}

// pointerIsNil is the emptiness check for a pointer word. It is the
// building block promoteThroughPointer uses for inner embedded pointers.
func pointerIsNil(p unsafe.Pointer) bool { return *(*unsafe.Pointer)(p) == nil }

func appendStructFields(fields []structField, t reflect.Type, offset uintptr, seen map[reflect.Type]*structType, canAddr bool) []structField {
	names := make(map[string]struct{})
	embedded := make([]embeddedField, 0, 10)

	for i, n := 0, t.NumField(); i < n; i++ {
		f := t.Field(i)

		var (
			name             = f.Name
			anonymous        = f.Anonymous
			isTag            = false
			flags            fieldFlags
			stringifyEnabled = false
			unexported       = len(f.PkgPath) != 0
		)

		if unexported && !anonymous { // unexported
			continue
		}

		if parts := strings.Split(f.Tag.Get("json"), ","); len(parts) != 0 {
			if len(parts[0]) != 0 {
				name, isTag = parts[0], true
			}

			if name == "-" && len(parts) == 1 { // ignored
				continue
			}

			if !isValidTag(name) {
				name = f.Name
			}

			for _, tag := range parts[1:] {
				switch tag {
				case "omitempty":
					flags |= fieldOmitEmpty
				case "omitzero":
					flags |= fieldOmitZero
				case "string":
					stringifyEnabled = true
				}
			}
		}

		if anonymous && !isTag { // embedded
			typ := f.Type
			ptr := f.Type.Kind() == reflect.Pointer

			if ptr {
				typ = f.Type.Elem()
			}

			if typ.Kind() == reflect.Struct {
				// When the embedded fields is inlined the fields can be looked
				// up by offset from the address of the wrapping object, so we
				// simply add the embedded struct fields to the list of fields
				// of the current struct type.
				subtype := constructStructType(typ, seen, canAddr)

				for j := range subtype.fields {
					embedded = append(embedded, embeddedField{
						index:      i<<32 | j,
						offset:     offset + f.Offset,
						pointer:    ptr,
						unexported: unexported,
						subtype:    subtype,
						subfield:   &subtype.fields[j],
					})
				}

				continue
			}

			if unexported { // ignore unexported non-struct types
				continue
			}
		}

		c := constructCodec(f.Type, seen, canAddr)

		if stringifyEnabled {
			c = stringify(&f, c)
		}

		empty, flags := omitFuncOf(f.Type, flags)
		fields = append(fields, structField{
			codec:  c,
			offset: offset + f.Offset,
			empty:  empty,
			tag:    isTag,
			flags:  flags,
			name:   name,
			index:  i << 32,
			typ:    f.Type,
			zero:   reflect.Zero(f.Type),
		})

		names[name] = struct{}{}
	}

	// Only unambiguous embedded fields must be serialized.
	ambiguousNames, ambiguousTags := ambiguousNameTagCount(names, embedded)

	for _, embfield := range embedded {
		subfield := *embfield.subfield

		if ambiguousNames[subfield.name] > 1 && (!subfield.tag || ambiguousTags[subfield.name] != 1) {
			continue // ambiguous embedded field
		}

		if embfield.pointer {
			subfield = promoteThroughPointer(embfield, subfield)
		} else {
			subfield.offset += embfield.offset
		}

		// To prevent dominant flags more than one level below the embedded one.
		subfield.tag = false

		// To ensure the order of the fields in the output is the same is in the
		// struct type.
		subfield.index = embfield.index

		fields = append(fields, subfield)
	}

	for i := range fields {
		fields[i].json = encodeString(fields[i].name, 0)
		fields[i].html = encodeString(fields[i].name, EscapeHTML)
		fields[i].keyPlain = "," + fields[i].json + ":"
		fields[i].keyPlainHTML = "," + fields[i].html + ":"
		fields[i].keyIndent = fields[i].json + ": "
		fields[i].keyIndentHTML = fields[i].html + ": "
	}

	sort.Slice(fields, func(i, j int) bool { return fields[i].index < fields[j].index })
	return fields
}

func ambiguousNameTagCount(names map[string]struct{}, embedded []embeddedField) (map[string]int, map[string]int) {
	ambiguousNames := make(map[string]int)
	ambiguousTags := make(map[string]int)

	// Embedded types can never override a field that was already present at
	// the top-level.
	for name := range names {
		ambiguousNames[name]++
		ambiguousTags[name]++
	}

	for _, embfield := range embedded {
		ambiguousNames[embfield.subfield.name]++
		if embfield.subfield.tag {
			ambiguousTags[embfield.subfield.name]++
		}
	}

	return ambiguousNames, ambiguousTags
}

func stringify(f *reflect.StructField, c codec) codec {
	// https://golang.org/pkg/encoding/json/#Marshal
	//
	// The "string" option signals that a field is stored as JSON inside
	// a JSON-encoded string. It applies only to fields of string,
	// floating point, integer, or boolean types. This extra level of
	// encoding is sometimes used when communicating with JavaScript
	// programs:
	typ := f.Type

	if typ.Kind() == reflect.Pointer {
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
		c.encode = constructStringEncodeFunc(c.encode)
		c.decode = constructStringToIntDecodeFunc(typ, c.decode)
	case reflect.Bool,
		reflect.Float32,
		reflect.Float64,
		reflect.String:
		c.encode = constructStringEncodeFunc(c.encode)
		c.decode = constructStringDecodeFunc(c.decode)
	}

	return c
}

func encodeString(s string, flags AppendFlags) string {
	b := make([]byte, 0, len(s)+2)
	e := encoder{flags: flags}
	b = e.doEncodeString(b, unsafe.Pointer(&s))
	return *(*string)(unsafe.Pointer(&b))
}

func constructPointerCodec(t reflect.Type, seen map[reflect.Type]*structType) codec {
	e := t.Elem()
	c := constructCodec(e, seen, true)
	return codec{
		encode: constructPointerEncodeFunc(e, c.encode),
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

func constructUnsupportedTypeDecodeFunc(t reflect.Type) decodeFunc {
	return func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return d.decodeUnmarshalTypeError(b, p, t)
	}
}

func constructJSONMarshalerEncodeFunc(t reflect.Type, pointer bool) encodeFunc {
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return e.encodeJSONMarshaler(b, p, t, pointer)
	}
}

func constructJSONUnmarshalerDecodeFunc(t reflect.Type, pointer bool) decodeFunc {
	return func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return d.decodeJSONUnmarshaler(b, p, t, pointer)
	}
}

func constructTextMarshalerEncodeFunc(t reflect.Type, pointer bool) encodeFunc {
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return e.encodeTextMarshaler(b, p, t, pointer)
	}
}

func constructTextUnmarshalerDecodeFunc(t reflect.Type, pointer bool) decodeFunc {
	return func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return d.decodeTextUnmarshaler(b, p, t, pointer)
	}
}

// constructInlineKeyEncodeFunc is constructInlineValueEncodeFunc for a map
// key of type t, a pointer-shaped type with a MarshalText method. A nil
// pointer key is named "", as in encoding/json, without calling the method.
func constructInlineKeyEncodeFunc(t reflect.Type, encode encodeFunc) encodeFunc {
	isPointer := t.Kind() == reflect.Pointer
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		if isPointer && p == nil {
			return e.appendTextMarshalerText(b, nil), nil
		}
		return encode(e, b, noescape(unsafe.Pointer(&p)))
	}
}

// textKeyName returns the name of k, a map key whose type has a MarshalText
// method, by which the keys are sorted: "" for a nil pointer, as in
// encoding/json, without calling the method.
func textKeyName(k reflect.Value) []byte {
	if k.Kind() == reflect.Pointer && k.IsNil() {
		return nil
	}
	tm, _ := k.Interface().(encoding.TextMarshaler)
	name, _ := tm.MarshalText()
	return name
}

// textKeyLess reports whether map key a sorts before b, keys whose type has
// a MarshalText method, by their names (see textKeyName).
func textKeyLess(a, b reflect.Value) bool {
	// This is a performance abomination but the use case is rare enough
	// that it shouldn't be a problem in practice.
	return string(textKeyName(a)) < string(textKeyName(b))
}

func constructInlineValueEncodeFunc(encode encodeFunc) encodeFunc {
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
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
	if t.Kind() == reflect.Interface {
		return false
	}
	x := reflect.Zero(t).Interface()
	return (*iface)(unsafe.Pointer(&x)).ptr == nil
}

func isValidTag(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		switch {
		case strings.ContainsRune("!#$%&()*+-./:<=>?@[]^_{|}~ ", c):
			// Backslash and quote chars are reserved, but
			// otherwise any punctuation chars are allowed
			// in a tag name.
		default:
			if !unicode.IsLetter(c) && !unicode.IsDigit(c) {
				return false
			}
		}
	}
	return true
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
		return func(p unsafe.Pointer) bool { return (*iface)(p).ptr == nil }
	}

	return func(unsafe.Pointer) bool { return false }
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
// type, including the fields promoted from embedded structs, and the codec
// for the type closes over it.
type structType struct {
	// fields lists the members to encode, in output order.
	fields []structField

	// fieldsIndex maps each JSON member name to its field, for the decoder's
	// exact-match lookup.
	fieldsIndex map[string]*structField

	// ficaseIndex maps each lower-cased member name to the first field
	// declared with it, for the decoder's case-insensitive fallback when an
	// exact match fails, as encoding/json does.
	ficaseIndex map[string]*structField

	// typ is the Go struct type, used in error messages.
	typ reflect.Type

	// pending is set instead of the fields above when the entry stands for
	// a named slice, array, map or pointer type whose codec is being built,
	// for each value of canAddr: see constructCodec.
	pending [2]*codec
}

// indirect returns a codec that calls c's functions as they are when it is
// called, for a type whose codec refers to itself and so is not finished
// when the reference is made.
func (c *codec) indirect() codec {
	return codec{
		encode: func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) { return c.encode(e, b, p) },
		decode: func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) { return c.decode(d, b, p) },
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

	// empty reports whether the value at the field's address is empty in
	// the omitempty sense. It is consulted only when fieldOmitEmpty is set.
	empty emptyFunc

	// tag reports that name came from a json struct tag rather than the Go
	// field name. When promoted fields collide on a name, a tagged field
	// dominates untagged ones; it is cleared on promotion so that dominance
	// does not carry more than one level up.
	tag bool

	// flags holds the per-field conditions the struct encoders test before
	// writing a field. They share one byte so that a field with neither set,
	// the common case, costs a single test in the encode loop.
	flags fieldFlags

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

	// index orders the fields as declared in the Go struct: the top-level
	// field index in the high 32 bits, and for a promoted field the index
	// within the embedded struct in the low 32 bits, so promoted fields sit
	// where their embedding field is declared.
	index int
}

// fieldFlags is the set of conditions in structField.flags.
type fieldFlags uint8

const (
	// fieldOmitEmpty marks a field whose emptiness check, empty, decides
	// whether it is written. It comes from the omitempty tag, and is also
	// synthesized for a field promoted through more than one level of
	// embedded struct pointers, whose inner pointer may be nil.
	fieldOmitEmpty fieldFlags = 1 << iota

	// fieldViaPointer marks a field promoted through an embedded struct
	// pointer. offset then addresses the outermost such pointer word in the
	// enclosing struct. The struct encoders skip the field when the pointer
	// is nil, as encoding/json does, and otherwise encode it at
	// target+ptrOffset. See issues #56 and #70.
	fieldViaPointer

	// fieldOmitZero marks a field tagged omitzero while its struct type is
	// built. omitFuncOf folds it into fieldOmitEmpty and the field's empty
	// function, so the struct encoders never see it.
	fieldOmitZero
)

// omitFuncOf returns the function that decides whether a field of type t,
// with the tag options in flags, is omitted, and the flags to keep. A field
// tagged omitzero is omitted when it is zero (see zeroFuncOf), and one
// tagged omitempty too when it is empty, as in encoding/json since Go 1.24.
func omitFuncOf(t reflect.Type, flags fieldFlags) (emptyFunc, fieldFlags) {
	empty := emptyFuncOf(t)
	if flags&fieldOmitZero == 0 {
		return empty, flags
	}
	isZero := zeroFuncOf(t)
	if flags&fieldOmitEmpty != 0 {
		isEmpty := empty
		empty = func(p unsafe.Pointer) bool { return isEmpty(p) || isZero(p) }
	} else {
		empty = isZero
	}
	return empty, flags&^fieldOmitZero | fieldOmitEmpty
}

// isZeroerType is the type of a value with an IsZero method, which the
// omitzero option calls.
var isZeroerType = reflect.TypeFor[interface{ IsZero() bool }]()

// zeroFuncOf returns the function that reports whether the value of type t
// at an address is zero for the omitzero option, as encoding/json does
// since Go 1.24: by its IsZero method, with a value or a pointer receiver,
// if t has one, and otherwise if it is its type's zero value. A nil
// pointer or interface, or an interface holding a nil pointer, is zero
// without a call of its IsZero method, which could panic.
//
// The method is called through the field's address, which jsoncolor always
// has, even for an unexported field, where encoding/json, before Go 1.27,
// panics.
func zeroFuncOf(t reflect.Type) emptyFunc {
	switch {
	case t.Kind() == reflect.Interface && t.Implements(isZeroerType):
		return func(p unsafe.Pointer) bool {
			v := reflect.NewAt(t, p).Elem()
			if v.IsNil() || (v.Elem().Kind() == reflect.Pointer && v.Elem().IsNil()) {
				return true
			}
			z, _ := v.Interface().(interface{ IsZero() bool })
			return z.IsZero()
		}

	case t.Kind() == reflect.Pointer && t.Implements(isZeroerType):
		return func(p unsafe.Pointer) bool {
			if *(*unsafe.Pointer)(p) == nil {
				return true
			}
			z, _ := reflect.NewAt(t, p).Elem().Interface().(interface{ IsZero() bool })
			return z.IsZero()
		}

	case reflect.PointerTo(t).Implements(isZeroerType):
		// A pointer's method set includes the value-receiver methods.
		return func(p unsafe.Pointer) bool {
			z, _ := reflect.NewAt(t, p).Interface().(interface{ IsZero() bool })
			return z.IsZero()
		}

	default:
		return func(p unsafe.Pointer) bool { return reflect.NewAt(t, p).Elem().IsZero() }
	}
}

func unmarshalTypeError(b []byte, t reflect.Type) error {
	return &UnmarshalTypeError{Value: strconv.Quote(prefix(b)), Type: t}
}

func unmarshalOverflow(b []byte, t reflect.Type) error {
	return &UnmarshalTypeError{Value: "number " + prefix(b) + " overflows", Type: t}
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
	return skipSpaces(r), unmarshalTypeError(b, t)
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
	textUnmarshalerType = reflect.TypeOf((*encoding.TextUnmarshaler)(nil)).Elem()
)
