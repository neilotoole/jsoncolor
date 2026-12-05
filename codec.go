package jsoncolor

import (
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
	"unicode"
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

// emptyFunc reports whether the value at p should be omitted under the
// omitempty or omitzero tag options; emptyFuncOf and zeroFuncOf build them.
// sortFunc orders a slice of map keys in place for SortMapKeys;
// constructMapCodec picks one by key type.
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
	c := constructCodec(t, structTypeCache{}, t.Kind() == reflect.Pointer)

	if inlined(t) {
		c.encode = constructInlineValueEncodeFunc(c.encode)
	} else if t.Kind() != reflect.Pointer && containsZeroOnCopy(t, map[reflect.Type]bool{}) {
		// As encoding/json does, copy a value that holds, by value, a
		// pointer-receiver IsZero field once, rather than once per
		// struct inside it (for example, per element of an array).
		c.encode = constructWritableCopyEncodeFunc(t, c.encode)
	}

	cacheStore(t, c, cache)
	return c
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
		c.encode = constructMapCycleEncodeFunc(t, c.encode)

	case reflect.Struct:
		c = constructStructCodec(t, seen, canAddr)

	case reflect.Pointer:
		c = constructPointerCodec(t, seen)

	default:
		c = constructUnsupportedTypeCodec(t)
	}

	p := reflect.PointerTo(t)

	if encode := constructMethodEncodeFunc(t, canAddr); encode != nil {
		c.encode = encode
	}

	switch {
	case p.Implements(jsonUnmarshalerType):
		c.decode = constructJSONUnmarshalerDecodeFunc(t, true)
	case p.Implements(textUnmarshalerType):
		c.decode = constructTextUnmarshalerDecodeFunc(t, true)
	}

	return c
}

// constructIntKeyCodec returns the codec of a map key of integer kind t
// without text methods: its decimal form, quoted, colored as a key.
func constructIntKeyCodec(t reflect.Type, seen structTypeCache) codec {
	c := constructCodec(t, seen, false)
	return codec{
		encode: constructStringEncodeFunc(c.encode, keyColor, false),
		decode: constructStringDecodeFunc(c.decode),
	}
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
		c.encode = constructMethodEncodeFunc(e, true)

		switch {
		case e.Implements(jsonUnmarshalerType):
			c.decode = constructJSONUnmarshalerDecodeFunc(e, false)
		case e.Implements(textUnmarshalerType):
			c.decode = constructTextUnmarshalerDecodeFunc(e, false)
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

	// Map keys are encoded as encoding/json does as of Go 1.27 (see
	// keyname.go). Keys are never addressable, so only value-receiver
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
			sortKeys = func(keys []reflect.Value) {
				sortKeysByName(keys, func(k reflect.Value) string { return k.String() })
			}
		} else {
			sortKeys = func(keys []reflect.Value) {
				sort.Slice(keys, func(i, j int) bool { return keys[i].String() < keys[j].String() })
			}
		}

	case (isIntKind(kind) || isUintKind(kind)) && !k.Implements(textAppenderType) && !k.Implements(textMarshalerType):
		// The decimal form only: MarshalJSON is never used for a key, so
		// the key is encoded as its kind's plain type.
		kc.encode = constructIntKeyCodec(basicTypeOf(kind), seen).encode
		if isIntKind(kind) {
			sortKeys = func(keys []reflect.Value) {
				sort.Slice(keys, func(i, j int) bool { return intStringsAreSorted(keys[i].Int(), keys[j].Int()) })
			}
		} else {
			sortKeys = func(keys []reflect.Value) {
				sort.Slice(keys, func(i, j int) bool { return uintStringsAreSorted(keys[i].Uint(), keys[j].Uint()) })
			}
		}

	default:
		// Named from the key's reflect.Value, which also covers pointer and
		// pointer-shaped keys, whose reflect.Value holds the key itself
		// rather than its address. A key that cannot be named fails when
		// the map has members; an empty map is "{}" whatever its key type.
		keyName = constructKeyNameFunc(k)
	}

	// A key is decoded through UnmarshalText when its type has one, even a
	// string-kind key, or when it is a pointer to such a type, which is
	// allocated; MarshalText alone does not make a key decodable. An integer
	// key is decoded from its decimal form, without its type's
	// UnmarshalJSON, which encoding/json never uses for keys. Full
	// key-decoding parity with Go 1.27 is tracked in
	// https://github.com/neilotoole/jsoncolor/issues/90.
	switch kind := k.Kind(); {
	case reflect.PointerTo(k).Implements(textUnmarshalerType):
		kc.decode = constructTextUnmarshalerDecodeFunc(k, true)
	case kind == reflect.Pointer && k.Implements(textUnmarshalerType):
		kc.decode = constructPointerDecodeFunc(k.Elem(), constructTextUnmarshalerDecodeFunc(k.Elem(), true))
	case kind == reflect.String:
		kc.decode = decoder.decodeString
	case isIntKind(kind), isUintKind(kind):
		kc.decode = constructIntKeyCodec(basicTypeOf(kind), seen).decode
	}

	// Every key type can be encoded (a key that cannot be named fails when
	// written); a key type that cannot be decoded makes decoding fail.
	unsupported := constructUnsupportedTypeCodec(t)

	if inlined(v) {
		vc.encode = constructInlineValueEncodeFunc(vc.encode)
	}

	if encode == nil {
		encode = constructMapEncodeFunc(t, mapKeyEncoding{encode: kc.encode, sort: sortKeys, name: keyName}, vc.encode)
	}

	decode := unsupported.decode
	if kc.decode != nil {
		decode = constructMapDecodeFunc(t, kc.decode, vc.decode)
	}

	return codec{
		encode: encode,
		decode: decode,
	}
}

// mapKeyEncoding is how a map's keys are written. Either encode writes a key
// from its address and sort, if set, orders keys for SortMapKeys; or name
// returns a key's member name from its reflect.Value, computed once per key
// for both sorting and writing.
type mapKeyEncoding struct {
	encode encodeFunc
	sort   sortFunc
	name   func(reflect.Value) (string, error)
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
	// The entry is registered before its fields are resolved, which stops
	// the recursion of a type that refers to itself: the reference gets this
	// structType, whose fields its encoder and decoder read when they run.
	key := structTypeKey{typ: t, canAddr: canAddr}
	if st := seen[key]; st != nil {
		return st
	}
	st := &structType{typ: t, resolving: true}
	seen[key] = st
	st.resolveFields(seen, canAddr, []reflect.Type{t})
	st.resolving = false
	return st
}

// resolveFields sets st's fields, and what depends on them, as
// appendStructFields resolves them; see there for chain.
func (st *structType) resolveFields(seen structTypeCache, canAddr bool, chain []reflect.Type) {
	t := st.typ
	st.fields, st.conflicts = appendStructFields(make([]structField, 0, t.NumField()), t, 0, seen, canAddr, chain)
	st.fieldsIndex = make(map[string]*structField, len(st.fields))
	st.ficaseIndex = make(map[string]*structField, len(st.fields))

	for i := range st.fields {
		if st.fields[i].flags&fieldZeroOnCopy != 0 {
			st.encodeCopy = true
		}
	}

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

// embeddedStructType returns the structType of t, a struct embedded (by
// value, or by pointer when canAddr is set) in the struct whose fields are
// being resolved along chain, for its fields to be promoted. It returns nil
// if t is on chain: t is then embedded in itself, and its fields are
// already there, less deep, so encoding/json does not promote them again.
//
// A t that is not on chain but whose fields are still being resolved is a
// struct being built further up, which a field leads back to: in
//
//	type B struct{ P *A }
//	type A struct{ B }
//
// building B builds the codec of P, so A's fields, so B's. B's fields are
// not known yet, so they are resolved once more here, for this promotion
// only, with B added to chain (#97).
func embeddedStructType(t reflect.Type, seen structTypeCache, canAddr bool, chain []reflect.Type) *structType {
	if slices.Contains(chain, t) {
		return nil
	}
	if st := seen[structTypeKey{typ: t, canAddr: canAddr}]; st != nil && st.resolving {
		promoted := &structType{typ: t}
		promoted.resolveFields(seen, canAddr, append(chain[:len(chain):len(chain)], t))
		return promoted
	}
	return constructStructType(t, seen, canAddr)
}

func constructStructEncodeFunc(st *structType) encodeFunc {
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		// encodeCopy is read here, not when the closure is built: a struct
		// type that refers to itself gets its encoder before its fields,
		// and so encodeCopy, are known. A struct already inside a writable
		// copy (a copied root or struct, or a map value) is not copied again.
		if st.encodeCopy && e.flags&writableCopy == 0 {
			c := reflect.New(st.typ)
			c.Elem().Set(reflect.NewAt(st.typ, p).Elem())
			p = c.UnsafePointer()
			e.flags |= writableCopy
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
// is wrapped in two cases: a field tagged omitempty or omitzero must be
// tested through the pointer (#59), and a field that is not omitempty but is itself promoted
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

// appendStructFields appends the fields of the struct type t, at offset,
// that encoding/json would encode or decode: its own and those promoted
// from the structs it embeds. chain lists the structs, t last, whose fields
// are being resolved to build the first one's; an embedded struct on it is
// skipped, as encoding/json skips a struct it has already visited. It also
// returns the names that conflict among t's fields, so that none is used.
//
// As in encoding/json, of the fields with a given name, those at the least
// depth of embedding are considered. If there is one, or exactly one of
// them is tagged with the name, it is used; otherwise the name conflicts.
// A struct's fields, and its conflicts, are each resolved once, and used,
// one level deeper, by each struct that embeds it: a deeper field with the
// name only matters if there is none less deep, as in encoding/json.
func appendStructFields(fields []structField, t reflect.Type, offset uintptr, seen structTypeCache, canAddr bool, chain []reflect.Type) ([]structField, []fieldConflict) { //nolint:gocognit // mirrors encoding/json's field-resolution rules
	direct := make([]structField, 0, t.NumField())
	embedded := make([]embeddedField, 0, 10)
	var embeddedConflicts []fieldConflict

	for i, n := 0, t.NumField(); i < n; i++ {
		f := t.Field(i)

		var (
			name             = f.Name
			anonymous        = f.Anonymous
			isTag            = false
			flags            fieldFlags
			stringifyEnabled = false
			unexported       = len(f.PkgPath) != 0
			omitEmpty        = false
			omitZero         = false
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
					omitEmpty = true
				case "omitzero":
					omitZero = true
				case "string":
					stringifyEnabled = true
				}
			}
		}

		if unexported && isTag && unexportedNamedFieldDropped(f.Type, omitZero) {
			continue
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
				// Fields reached through an embedded pointer are
				// addressable, whatever the outer struct is.
				subtype := embeddedStructType(typ, seen, canAddr || ptr, chain)
				if subtype == nil {
					continue
				}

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
				for _, c := range subtype.conflicts {
					c.depth++
					embeddedConflicts = append(embeddedConflicts, c)
				}

				continue
			}

			if unexported { // ignore unexported non-struct types
				continue
			}
		}

		c := constructCodec(f.Type, seen, canAddr)

		if stringifyEnabled {
			// A marshaling method takes precedence over the string option,
			// in each direction, as in encoding/json. Number has one (in
			// Go 1.27, MarshalJSONTo), which quotes it under the option, but
			// is encoded here without it, so it is quoted here too.
			wrapEncode := constructMethodEncodeFunc(f.Type, canAddr) == nil ||
				f.Type == numberType || f.Type == numberPtrType
			wrapDecode := !hasUnmarshalingMethods(f.Type)
			c = stringify(&f, c, wrapEncode, wrapDecode)
		}

		empty := omitFuncOf(f.Type, omitEmpty, omitZero)
		if omitEmpty || omitZero {
			flags |= fieldOmitEmpty
		}
		if omitZero && !canAddr && hasPointerIsZero(f.Type) {
			flags |= fieldZeroOnCopy
		}

		direct = append(direct, structField{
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
	}

	fields, conflicts := appendDominantFields(fields, direct, embedded, embeddedConflicts)

	for i := range fields {
		fields[i].json = encodeString(fields[i].name, 0)
		fields[i].html = encodeString(fields[i].name, EscapeHTML)
		fields[i].keyPlain = "," + fields[i].json + ":"
		fields[i].keyPlainHTML = "," + fields[i].html + ":"
		fields[i].keyIndent = fields[i].json + ": "
		fields[i].keyIndentHTML = fields[i].html + ": "
	}

	sort.Slice(fields, func(i, j int) bool { return fields[i].index < fields[j].index })
	return fields, conflicts
}

// appendDominantFields appends to fields, of the candidates for each name,
// the field encoding/json uses, and returns the names that conflict; see
// appendStructFields. direct are the struct's own fields, and embedded and
// embeddedConflicts the fields and conflicts of the structs it embeds, at
// their depths there.
func appendDominantFields(fields, direct []structField, embedded []embeddedField, embeddedConflicts []fieldConflict) (_ []structField, conflicts []fieldConflict) {
	// Resolve each name among the candidates for it: the struct's own fields
	// at depth 0, then the promoted fields and conflicts, one level deeper than in
	// the struct embedding them. A conflict stands for two fields at its
	// depth, both tagged or neither.
	type nameState struct {
		depth          int32
		count, tagged  int
		only, taggedAt int // candidate indexes
	}
	type candidate struct {
		name  string
		depth int32
		tag   bool
		// field is an index into direct, or into embedded less len(direct);
		// -1 for a conflict.
		field int
	}
	cands := make([]candidate, 0, len(direct)+len(embedded)+len(embeddedConflicts))
	for i := range direct {
		cands = append(cands, candidate{name: direct[i].name, tag: direct[i].tag, field: i})
	}
	for i := range embedded {
		sf := embedded[i].subfield
		cands = append(cands, candidate{name: sf.name, depth: sf.depth + 1, tag: sf.tag, field: len(direct) + i})
	}
	for _, c := range embeddedConflicts {
		cands = append(cands, candidate{name: c.name, depth: c.depth, tag: c.tagged, field: -1})
	}

	states := make(map[string]*nameState, len(cands))
	order := make([]string, 0, len(cands))
	for i, c := range cands {
		count, tagged := 1, 0
		if c.field < 0 {
			count = 2
		}
		if c.tag {
			tagged = count
		}
		ns := states[c.name]
		switch {
		case ns == nil:
			ns = &nameState{}
			states[c.name] = ns
			order = append(order, c.name)
			fallthrough
		case c.depth < ns.depth:
			*ns = nameState{depth: c.depth, only: i, taggedAt: -1}
		case c.depth > ns.depth:
			continue
		}
		ns.count += count
		ns.tagged += tagged
		if tagged == 1 {
			ns.taggedAt = i
		}
	}

	for _, name := range order {
		ns := states[name]
		var at int
		switch {
		case ns.count == 1:
			at = ns.only
		case ns.tagged == 1:
			at = ns.taggedAt
		default:
			conflicts = append(conflicts, fieldConflict{name: name, depth: ns.depth, tagged: ns.tagged > 1})
			continue
		}

		k := cands[at].field
		if k < len(direct) {
			fields = append(fields, direct[k])
			continue
		}

		embfield := embedded[k-len(direct)]
		subfield := *embfield.subfield

		if embfield.pointer {
			subfield = promoteThroughPointer(embfield, subfield)
		} else {
			subfield.offset += embfield.offset
		}

		subfield.depth = cands[at].depth

		// To ensure the order of the fields in the output is the same is in the
		// struct type.
		subfield.index = embfield.index

		fields = append(fields, subfield)
	}
	return fields, conflicts
}

// fieldConflict is a name that two or more fields of a struct have at the
// least depth at which any field has it, either all tagged with it or none,
// so that encoding/json uses none of them; see appendStructFields.
type fieldConflict struct {
	name   string
	depth  int32
	tagged bool
}

// wrapEncode and wrapDecode select the directions the option applies to: a
// field whose type has a marshaling or unmarshaling method is encoded or
// decoded by the method alone, as in encoding/json.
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
			c.decode = constructStringToIntDecodeFunc(typ, c.decode)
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
		if wrapDecode {
			c.decode = constructStringDecodeFunc(c.decode)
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

func constructJSONMarshalerToEncodeFunc(t reflect.Type, pointer bool) encodeFunc {
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return e.encodeJSONMarshalerTo(b, p, t, pointer)
	}
}

func constructTextAppenderEncodeFunc(t reflect.Type, pointer bool) encodeFunc {
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return e.encodeTextAppender(b, p, t, pointer)
	}
}

// constructMethodEncodeFunc returns the encodeFunc for a value of type t that
// marshals itself, or nil if t's own encoding applies. As in encoding/json
// (Go 1.27), the methods rank MarshalJSON, then AppendText, then MarshalText;
// each counts when t has it, or when *t has it and the value is addressable
// (canAddr). The first method found wins, so an addressable value whose
// pointer has MarshalJSON uses it even if t itself has MarshalText.
func constructMethodEncodeFunc(t reflect.Type, canAddr bool) encodeFunc {
	methods := [...]struct {
		iface     reflect.Type
		construct func(reflect.Type, bool) encodeFunc
	}{
		{jsonMarshalerToType, constructJSONMarshalerToEncodeFunc},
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
			if m.iface != nil && t == m.iface {
				return constructNilPointerMethodEncodeFunc(t, m.construct(t, false))
			}
		}
		return nil
	}

	p := reflect.PointerTo(t)
	for _, m := range methods {
		if m.iface == nil {
			continue // MarshalJSONTo without the jsonv2 experiment
		}
		switch {
		case t.Implements(m.iface):
			return m.construct(t, false)
		case canAddr && p.Implements(m.iface):
			return m.construct(t, true)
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

// hasUnmarshalingMethods reports whether t, or a pointer to t, implements
// an unmarshaling interface that the decoder calls. json/v2's
// UnmarshalJSONFrom is not among them yet (#90), so a type with only that
// method is still decoded as before.
func hasUnmarshalingMethods(t reflect.Type) bool {
	return implementsAny(t, jsonUnmarshalerType, textUnmarshalerType)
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

// sortKeysByName sorts map keys by member name, as encoding/json (Go 1.27)
// does for keys that are not of a plain string type: by the name as written,
// in which each invalid UTF-8 byte has become U+FFFD. name returns a key's
// unescaped name; it is called once per key.
func sortKeysByName(keys []reflect.Value, name func(reflect.Value) string) {
	names := make([]string, len(keys))
	for i, k := range keys {
		names[i] = toValidUTF8(name(k))
	}
	sort.Sort(keysByName{keys: keys, names: names})
}

// sortKeysAndNames sorts map keys and their names together, by name as
// sortKeysByName does. names keeps each key's name as returned, which the
// encoder writes; only the comparison uses the U+FFFD form.
func sortKeysAndNames(keys []reflect.Value, names []string) {
	sortNames := make([]string, len(names))
	for i, n := range names {
		sortNames[i] = toValidUTF8(n)
	}
	sort.Sort(keysAndNamesByName{keys: keys, names: names, sortNames: sortNames})
}

type keysAndNamesByName struct {
	keys             []reflect.Value
	names, sortNames []string
}

func (s keysAndNamesByName) Len() int           { return len(s.keys) }
func (s keysAndNamesByName) Less(i, j int) bool { return s.sortNames[i] < s.sortNames[j] }
func (s keysAndNamesByName) Swap(i, j int) {
	s.keys[i], s.keys[j] = s.keys[j], s.keys[i]
	s.names[i], s.names[j] = s.names[j], s.names[i]
	s.sortNames[i], s.sortNames[j] = s.sortNames[j], s.sortNames[i]
}

type keysByName struct {
	keys  []reflect.Value
	names []string
}

func (s keysByName) Len() int           { return len(s.keys) }
func (s keysByName) Less(i, j int) bool { return s.names[i] < s.names[j] }
func (s keysByName) Swap(i, j int) {
	s.keys[i], s.keys[j] = s.keys[j], s.keys[i]
	s.names[i], s.names[j] = s.names[j], s.names[i]
}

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

func constructTextUnmarshalerDecodeFunc(t reflect.Type, pointer bool) decodeFunc {
	return func(d decoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return d.decodeTextUnmarshaler(b, p, t, pointer)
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
		if constructMethodEncodeFunc(t, false) != nil {
			return false // its marshaling method encodes it, not its fields
		}
	}

	switch t.Kind() {
	case reflect.Array:
		return t.Len() != 0 && containsZeroOnCopy(t.Elem(), seen)
	case reflect.Struct:
		for i := range t.NumField() {
			f := t.Field(i)
			parts := strings.Split(f.Tag.Get("json"), ",")
			if parts[0] == "-" && len(parts) == 1 {
				continue
			}
			omitZero := slices.Contains(parts[1:], "omitzero")

			// As in appendStructFields: an embedded struct without a JSON
			// name has its fields promoted, and its own options ignored; an
			// unexported field is written only if embedded, and then only if
			// it is a struct, or, given a JSON name, if it is not dropped.
			ft := f.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			promoted := f.Anonymous && parts[0] == "" && ft.Kind() == reflect.Struct
			if !f.IsExported() {
				switch {
				case !f.Anonymous:
					continue
				case parts[0] == "":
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

	// ficaseIndex maps each lower-cased member name to the first field
	// declared with it, for the decoder's case-insensitive fallback when an
	// exact match fails, as encoding/json does.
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

	// conflicts lists the names that conflict among the struct's fields, so
	// that no field has them, for the structs that embed it.
	conflicts []fieldConflict

	// resolving is set while the fields are being resolved; see
	// embeddedStructType.
	resolving bool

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

	// empty reports whether the field should be omitted: whether the value at
	// its address is empty (omitempty), zero (omitzero), or either (both). It
	// is consulted only when fieldOmitEmpty is set.
	empty emptyFunc

	// tag reports that name came from a json struct tag rather than the Go
	// field name. When fields at the same depth collide on a name, a tagged
	// field dominates untagged ones.
	tag bool

	// flags holds the per-field conditions the struct encoders test before
	// writing a field. They share one byte so that a field with neither set,
	// the common case, costs a single test in the encode loop.
	flags fieldFlags

	// depth is how many embedded structs deep the field is: 0 for the
	// struct's own fields. Of fields with the same name, the least deep
	// dominate.
	depth int32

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

func inputError(b []byte, t reflect.Type) ([]byte, error) {
	if len(b) == 0 {
		return nil, unexpectedEOF(b)
	}
	_, r, err := parseValue(b)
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
	textAppenderType    = reflect.TypeOf((*encoding.TextAppender)(nil)).Elem()
	textUnmarshalerType = reflect.TypeOf((*encoding.TextUnmarshaler)(nil)).Elem()
)
