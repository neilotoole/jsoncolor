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
// omitempty or omitzero tag options; emptyFuncOf and zeroFuncOf build them. sortFunc orders a slice of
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

func constructStringCodec(t reflect.Type, seen structTypeCache, canAddr bool) codec {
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
	var sortKeys sortFunc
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

	if k.Implements(textMarshalerType) || reflect.PointerTo(k).Implements(textUnmarshalerType) {
		kc.encode = constructTextMarshalerEncodeFunc(k, false)
		kc.decode = constructTextUnmarshalerDecodeFunc(k, true)

		sortKeys = func(keys []reflect.Value) {
			sort.Slice(keys, func(i, j int) bool {
				// This is a performance abomination but the use case is rare
				// enough that it shouldn't be a problem in practice.
				tm1, _ := keys[i].Interface().(encoding.TextMarshaler)
				tm2, _ := keys[j].Interface().(encoding.TextMarshaler)
				k1, _ := tm1.MarshalText()
				k2, _ := tm2.MarshalText()
				return string(k1) < string(k2)
			})
		}
	} else {
		switch k.Kind() {
		case reflect.String:
			kc.encode = encoder.encodeKey
			kc.decode = decoder.decodeString

			sortKeys = func(keys []reflect.Value) {
				sort.Slice(keys, func(i, j int) bool { return keys[i].String() < keys[j].String() })
			}

		case reflect.Int,
			reflect.Int8,
			reflect.Int16,
			reflect.Int32,
			reflect.Int64:
			kc = constructStringCodec(k, seen, false)

			sortKeys = func(keys []reflect.Value) {
				sort.Slice(keys, func(i, j int) bool { return intStringsAreSorted(keys[i].Int(), keys[j].Int()) })
			}

		case reflect.Uint,
			reflect.Uintptr,
			reflect.Uint8,
			reflect.Uint16,
			reflect.Uint32,
			reflect.Uint64:
			kc = constructStringCodec(k, seen, false)

			sortKeys = func(keys []reflect.Value) {
				sort.Slice(keys, func(i, j int) bool { return uintStringsAreSorted(keys[i].Uint(), keys[j].Uint()) })
			}

		default:
			return constructUnsupportedTypeCodec(t)
		}
	}

	if inlined(v) {
		vc.encode = constructInlineValueEncodeFunc(vc.encode)
	}

	if encode == nil {
		encode = constructMapEncodeFunc(t, kc.encode, vc.encode, sortKeys)
	}

	return codec{
		encode: encode,
		decode: constructMapDecodeFunc(t, kc.decode, vc.decode),
	}
}

func constructMapEncodeFunc(t reflect.Type, encodeKey, encodeValue encodeFunc, sortKeys sortFunc) encodeFunc {
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		return e.encodeMap(b, p, t, encodeKey, encodeValue, sortKeys)
	}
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
		st.fields = appendStructFields(st.fields, t, 0, seen, canAddr)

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

	return st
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

func appendStructFields(fields []structField, t reflect.Type, offset uintptr, seen structTypeCache, canAddr bool) []structField { //nolint:gocognit // mirrors encoding/json's field-resolution rules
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

		if unexported && isTag {
			// An unexported embedded field given a JSON name is a regular
			// field, which encoding/json drops, in both directions, unless it
			// is a struct, or a pointer to one, that it never needs to call a
			// method on: methods of an unexported field cannot be called. So
			// it is dropped when its type has a marshaling or unmarshaling
			// method, or IsZero under omitzero.
			tf := f.Type
			if tf.Kind() == reflect.Pointer && tf.Name() == "" {
				tf = tf.Elem()
			}
			if tf.Kind() != reflect.Struct ||
				implementsAny(tf, allMethodTypes()...) ||
				(omitZero && implementsAny(tf, isZeroerType)) {
				continue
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
				// Fields reached through an embedded pointer are
				// addressable, whatever the outer struct is.
				subtype := constructStructType(typ, seen, canAddr || ptr)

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

		empty := omitFuncOf(f.Type, omitEmpty, omitZero)
		if omitEmpty || omitZero {
			flags |= fieldOmitEmpty
		}
		if omitZero && !canAddr && hasPointerIsZero(f.Type) {
			flags |= fieldZeroOnCopy
		}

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

func constructPointerCodec(t reflect.Type, seen structTypeCache) codec {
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

func inlined(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Pointer:
		return true
	case reflect.Map:
		return true
	case reflect.Struct:
		return t.NumField() == 1 && inlined(t.Field(0).Type)
	default:
		return false
	}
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

// containsZeroOnCopy reports whether a value of type t holds, by value (in
// its fields and array elements, not behind pointers, slices, maps or
// interfaces), a field tagged omitzero whose type has IsZero only through a
// pointer receiver. It may over-report, which costs only a copy.
func containsZeroOnCopy(t reflect.Type, seen map[reflect.Type]bool) bool {
	if seen[t] {
		return false
	}
	seen[t] = true

	switch t.Kind() {
	case reflect.Array:
		return containsZeroOnCopy(t.Elem(), seen)
	case reflect.Struct:
		for i := range t.NumField() {
			f := t.Field(i)
			parts := strings.Split(f.Tag.Get("json"), ",")
			if parts[0] == "-" && len(parts) == 1 {
				continue
			}
			if slices.Contains(parts[1:], "omitzero") && hasPointerIsZero(f.Type) {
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

// allMethodTypes returns the marshaling and unmarshaling interfaces that
// encoding/json (Go 1.27) recognizes. The json/v2 ones are nil without the
// jsonv2 experiment.
func allMethodTypes() []reflect.Type {
	return []reflect.Type{
		jsonMarshalerToType, jsonMarshalerType, textAppenderType, textMarshalerType,
		jsonUnmarshalerFromType, jsonUnmarshalerType, textUnmarshalerType,
	}
}

// zeroFuncOf returns the check behind the omitzero tag option, as in
// encoding/json: a field is zero if its type's IsZero method reports so, or,
// when the type has no such method, if it is the zero value of its type
// (reflect.Value.IsZero). The method is used whether it has a value or a
// pointer receiver; a nil pointer or interface counts as zero without
// calling it. A pointer-receiver IsZero is called on the field in place:
// when the field is not addressable, the struct encoder first copies the
// struct to writable memory (fieldZeroOnCopy).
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
	// writable memory. As encoding/json does, the encoder copies the struct
	// and both checks and encodes the copy, so the method may write to its
	// receiver and the output reflects what it wrote.
	encodeCopy bool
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
	textUnmarshalerType = reflect.TypeOf((*encoding.TextUnmarshaler)(nil)).Elem()
	textAppenderType    = reflect.TypeOf((*encoding.TextAppender)(nil)).Elem()
)
