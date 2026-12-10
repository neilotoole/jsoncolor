package jsoncolor

import (
	"reflect"
	"unsafe"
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
// (Go 1.27.4's encoding/json panics there instead.) It is a new error each
// time, since decodeStruct adds the member's name to it.
func rawFallbackNotObjectError() error {
	return &UnmarshalTypeError{Value: valueObject, Type: rawMessageType}
}
