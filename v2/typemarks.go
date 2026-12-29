package json

import (
	"bytes"
	"encoding"
	"encoding/base64"
	stdjson "encoding/json"
	"encoding/json/jsontext"
	stdjson2 "encoding/json/v2"
	"errors"
	"reflect"
	"strconv"
	"sync"
	"time"
)

// A typeMark records that the value encoded at an output offset has a Go
// type with a color of its own. A mark is applied only after verify confirms
// that a string token with the expected path, and the expected text, starts
// there. Otherwise the token keeps its plain token color.
type typeMark struct {
	path  jsontext.Pointer
	check textCheck
	token []byte // The token text, for checkExact.
	color Color
}

// textCheck says what verify checks of a marked token's text.
type textCheck uint8

const (
	checkNone   textCheck = iota // The text comes from user code.
	checkExact                   // The text is the mark's token.
	checkNumber                  // A quoted JSON number, or a non-finite one.
	checkBool                    // A quoted true or false.
)

// matches reports whether raw, a string token, has the text the mark
// expects.
func (m *typeMark) matches(raw []byte) bool {
	switch m.check {
	case checkExact:
		return bytes.Equal(raw, m.token)
	case checkNumber:
		text := raw[1 : len(raw)-1]
		switch string(text) {
		case "NaN", "Infinity", "-Infinity":
			return true
		}
		return len(text) > 0 && (text[0] == '-' || '0' <= text[0] && text[0] <= '9') &&
			jsontext.Value(text).IsValid()
	case checkBool:
		return string(raw) == `"true"` || string(raw) == `"false"`
	default:
		return true
	}
}

// observer holds marshal functions that record marks and decline with
// errors.ErrUnsupported, so stdlib encodes every value as it would without
// them. observeAny runs ahead of the caller's marshalers and the rest after.
//
// A function that matches every type makes stdlib marshal an empty
// omitempty field that it would otherwise omit unseen, and then remove it.
// Where that would fail or keep the field, which the string and format
// options can do, observeRest writes null for stdlib to remove instead
// (see frame).
type observer struct {
	enc     *jsontext.Encoder // Stdlib's, the first that observeAny sees.
	palette *Palette
	caller  *Marshalers
	numbers bool         // Whether to mark numbers and bools quoted as strings.
	marks   []offsetMark // In increasing order of offset.
	frames  []frame      // The structs being written, innermost last.
}

// A frame is a struct that stdlib is writing as an object, and whose
// members need attention (see structInfoFor).
type frame struct {
	info  *structInfo
	depth int     // The object's stack depth.
	stack []int64 // The encoder's length at each level below depth, inside the object.
	last  int     // The index of the last field written, or -1.
	count int64   // The object's length when that field's value began.
}

type offsetMark struct {
	offset int64
	typeMark
}

// options returns observeAny, then the caller's marshalers, then the rest
// of the observer's. observeAny only declines, so the caller's still take
// precedence.
func (o *observer) options() Options {
	return stdjson2.WithMarshalers(stdjson2.JoinMarshalers(
		stdjson2.MarshalToFunc(o.observeAny),
		o.caller,
		stdjson2.MarshalToFunc(o.observeTime),
		stdjson2.MarshalToFunc(o.observeTextAppender),
		stdjson2.MarshalToFunc(o.observeTextMarshaler),
		stdjson2.MarshalToFunc(o.observeRest),
	))
}

// observeAny runs first for every value, even one a caller's marshaler
// encodes. It runs first of all for the top-level value, so the first
// encoder it sees is stdlib's.
//
// Output only grows, so a mark at or past the offset where a value starts
// was made for output that stdlib took back: omitempty encodes a value,
// then removes it if it is empty, and an embedded fallback may then write a
// member with the same name in its place. Those marks are cleared. Marks
// for this value are made again by the functions after this one. A frame
// deeper than the value has ended, and field is called for every value,
// even one that a caller's marshaler encodes.
func (o *observer) observeAny(active *jsontext.Encoder, _ any) error {
	if o.enc == nil {
		o.enc = active
	}
	if active == o.enc {
		o.clearFrom(active.OutputOffset())
		depth := active.StackDepth()
		n := len(o.frames)
		for n > 0 && o.frames[n-1].depth > depth {
			n--
		}
		o.frames = o.frames[:n]
		if n > 0 {
			o.field(active)
		}
	}
	return errors.ErrUnsupported
}

// field returns the struct field whose value is about to be encoded on
// active, if it belongs to the innermost frame. observeAny calls it for each
// value, so that it can tell the fields from the members of an embedded
// fallback map, which follow them.
func (o *observer) field(active *jsontext.Encoder) (*frame, *fieldInfo) {
	n := len(o.frames)
	if n == 0 || active != o.enc {
		return nil, nil
	}
	fr := &o.frames[n-1]
	if active.StackDepth() != fr.depth {
		return nil, nil
	}
	kind, count := active.StackIndex(fr.depth)
	if kind != jsontext.KindBeginObject || count%2 == 0 {
		return nil, nil // A name.
	}
	for i, length := range fr.stack {
		if _, got := active.StackIndex(i); got != length {
			return nil, nil // Another object at the same depth.
		}
	}
	i, ok := fr.info.byName[active.StackPointer().LastToken()]
	switch {
	case !ok:
		return nil, nil
	case i > fr.last:
		// Stdlib writes the fields in order.
		fr.last, fr.count = i, count
	case i < fr.last || count != fr.count:
		return nil, nil // A member of an embedded fallback.
	}
	// Otherwise it is the same field again: what a pointer points to, the
	// value in an interface, or a value a method encodes for it.
	return fr, &fr.info.fields[i]
}

// pushFrame records that stdlib is about to write a struct with info as an
// object on active.
func (o *observer) pushFrame(active *jsontext.Encoder, info *structInfo) {
	depth := active.StackDepth()
	stack := make([]int64, depth+1)
	for i := range stack {
		_, stack[i] = active.StackIndex(i)
	}
	stack[depth]++ // The object itself.
	o.frames = append(o.frames, frame{info: info, depth: depth + 1, stack: stack, last: -1})
}

// clearFrom removes the marks at offset or after it.
func (o *observer) clearFrom(offset int64) {
	n := len(o.marks)
	for n > 0 && o.marks[n-1].offset >= offset {
		n--
	}
	o.marks = o.marks[:n]
}

func (o *observer) observeTime(active *jsontext.Encoder, t time.Time) error {
	if token, err := t.MarshalJSON(); err == nil {
		o.mark(active, typeMark{check: checkExact, token: token, color: o.palette.Time})
	}
	return errors.ErrUnsupported
}

func (o *observer) observeTextAppender(active *jsontext.Encoder, v encoding.TextAppender) error {
	return o.observeText(active, v)
}

func (o *observer) observeTextMarshaler(active *jsontext.Encoder, v encoding.TextMarshaler) error {
	return o.observeText(active, v)
}

// observeText marks a value that stdlib encodes with its text method. Stdlib
// calls these functions only where it would use that method itself, so the
// pointer receiver of an unaddressable value is excluded. Its JSON methods
// and the time encoder take precedence over the text methods.
func (o *observer) observeText(active *jsontext.Encoder, v any) error {
	t := reflect.TypeOf(v)
	if t == nil || t == timeType || (t.Kind() == reflect.Pointer && t.Elem() == timeType) || hasJSONMethod(t) {
		return errors.ErrUnsupported
	}
	color := o.palette.TextMarshaler
	if color.IsZero() {
		color = o.palette.String
	}
	if t.Kind() == reflect.Pointer && !t.Elem().Implements(textAppenderType) && !t.Elem().Implements(textMarshalerType) {
		if legacy, _ := stdjson2.GetOption(active.Options(), stdjson.CallMethodsWithLegacySemantics); legacy {
			// Under the legacy semantics, stdlib doesn't call a pointer
			// method on an unaddressable value, but still calls this
			// function. Whether it calls the method can't be told from here
			// without calling it, so the value keeps the String color.
			return errors.ErrUnsupported
		}
	}
	// The text comes from user code, so only the token's kind and path are
	// verified, not its text.
	o.mark(active, typeMark{check: checkNone, color: color})
	return errors.ErrUnsupported
}

// observeRest runs for every value that the caller's marshalers don't
// encode, last. It writes null for an empty field that stdlib would omit
// unseen without the observer, notes a struct that stdlib is about to
// write, and marks bytes, and numbers and bools quoted as strings.
func (o *observer) observeRest(active *jsontext.Encoder, v any) error {
	if active != o.enc {
		return errors.ErrUnsupported // An encoder that user code created for itself.
	}
	// Stdlib passes a pointer to an addressable value, since the pointer
	// also implements any.
	rv := reflect.ValueOf(v).Elem()
	fr, f := o.field(active)
	if f != nil && f.risky() && rv.Type() == f.typ && isEmpty(rv) {
		if legacy, _ := stdjson2.GetOption(active.Options(), stdjson.OmitEmptyWithLegacySemantics); !legacy {
			// Stdlib removes the null, as it would have omitted the field.
			// That leaves the encoder as it was, so close the field: a
			// member with its name is now from an embedded fallback.
			fr.count = -1
			return active.WriteToken(jsontext.Null)
		}
	}
	switch kind := rv.Kind(); {
	case kind == reflect.Struct:
		if !hasAnyMethod(rv.Type()) {
			if info := structInfoFor(rv.Type()); info != nil {
				o.pushFrame(active, info)
			}
		}
	case kind == reflect.Slice || kind == reflect.Array:
		o.markBytes(active, rv)
	case kind == reflect.Bool:
		if o.numbers && f != nil && f.stringTag && !hasAnyMethod(rv.Type()) {
			o.mark(active, typeMark{check: checkBool, color: o.palette.Bool})
		}
	case rv.Type() == jsonNumberType || reflect.Int <= kind && kind <= reflect.Float64:
		// The method of json.Number writes the number, quoted under the
		// string option. A time.Duration is a number too, unless a format
		// writes it as text, which checkNumber rejects.
		if o.numbers && (rv.Type() == jsonNumberType || !hasAnyMethod(rv.Type())) {
			if f != nil && f.stringTag {
				o.mark(active, typeMark{check: checkNumber, color: o.palette.Number})
			} else if stringify, _ := stdjson2.GetOption(active.Options(), stdjson2.StringifyNumbers); stringify {
				o.mark(active, typeMark{check: checkNumber, color: o.palette.Number})
			}
		}
	}
	return errors.ErrUnsupported
}

// markBytes marks a byte slice or byte array, including a named one, that
// stdlib encodes as base64.
func (o *observer) markBytes(active *jsontext.Encoder, rv reflect.Value) {
	if rv.Type().Elem().Kind() != reflect.Uint8 ||
		hasAnyMethod(rv.Type()) || hasAnyMethod(rv.Type().Elem()) {
		return
	}
	b := make([]byte, rv.Len())
	if rv.Type().Elem() == byteType {
		reflect.Copy(reflect.ValueOf(b), rv)
	} else if legacy, _ := stdjson2.GetOption(active.Options(), stdjson.FormatBytesWithLegacySemantics); legacy {
		// Only the legacy semantics use base64 for a named byte type.
		for i := range b {
			b[i] = byte(rv.Index(i).Uint()) //nolint:gosec // The element kind is Uint8.
		}
	} else {
		return // An array of numbers.
	}
	token := make([]byte, base64.StdEncoding.EncodedLen(len(b))+2)
	token[0], token[len(token)-1] = '"', '"'
	base64.StdEncoding.Encode(token[1:], b)
	o.mark(active, typeMark{check: checkExact, token: token, color: o.palette.Bytes})
}

// mark records m for the value about to be encoded on active.
func (o *observer) mark(active *jsontext.Encoder, m typeMark) {
	if active != o.enc {
		return // An encoder that user code created for itself.
	}
	if fr, f := o.field(active); f != nil {
		switch {
		case f.format && m.check == checkNone:
			// A format can change text that comes from user code, so
			// the token might not be the value's own.
			return
		case f.omitempty && fr.info.embed == rawFallback:
			// If omitempty removes the value, an embedded jsontext.Value
			// may write a member with the same name and offset, with no
			// marshal call to clear the mark.
			return
		}
	}
	if offset, path, ok := o.location(active); ok {
		o.clearFrom(offset)
		m.path = path
		o.marks = append(o.marks, offsetMark{offset, m})
	}
}

// location returns the offset and path of the value about to be encoded on
// active. It reports false for an object name, which takes the Key color.
func (o *observer) location(active *jsontext.Encoder) (int64, jsontext.Pointer, bool) {
	kind, count := active.StackIndex(active.StackDepth())
	if kind == jsontext.KindBeginObject && count%2 == 0 {
		return 0, "", false
	}
	path := active.StackPointer()
	if kind == jsontext.KindBeginArray {
		if count > 0 {
			path = path.Parent() // The encoder points at the previous element.
		}
		path = path.AppendToken(strconv.FormatInt(count, 10))
	}
	return active.OutputOffset(), path, true
}

// verify maps the recorded marks to the offsets of the string tokens they
// describe. A mark is dropped unless a string token at its path starts at
// its offset, after punctuation and whitespace only, with the expected text
// where that is known.
func (o *observer) verify(plain []byte) map[int]Color {
	if len(o.marks) == 0 {
		return nil
	}
	dec := jsontext.NewDecoder(bytes.NewReader(plain),
		jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
	marks := make(map[int64]typeMark, len(o.marks))
	for _, m := range o.marks {
		marks[m.offset] = m.typeMark
	}
	starts := make(map[int]Color, len(o.marks))
	for dec.InputOffset() < int64(len(plain)) {
		offset := dec.InputOffset()
		token, err := dec.ReadToken()
		if err != nil {
			return nil // Use token colors if verification cannot finish.
		}
		mark, ok := marks[offset]
		if !ok || token.Kind() != jsontext.KindString || dec.StackPointer() != mark.path {
			continue
		}
		end := int(dec.InputOffset())
		raw := bytes.TrimLeft(plain[offset:end], ",: \t\r\n")
		if mark.matches(raw) {
			starts[end-len(raw)] = mark.color
		}
	}
	return starts
}

var (
	timeType          = reflect.TypeFor[time.Time]()
	jsonNumberType    = reflect.TypeFor[stdjson.Number]()
	byteType          = reflect.TypeFor[byte]()
	marshalerToType   = reflect.TypeFor[stdjson2.MarshalerTo]()
	marshalerType     = reflect.TypeFor[stdjson2.Marshaler]()
	textAppenderType  = reflect.TypeFor[encoding.TextAppender]()
	textMarshalerType = reflect.TypeFor[encoding.TextMarshaler]()
)

// hasJSONMethod reports whether t, or a pointer to it, has a JSON marshal
// method, which stdlib prefers to a text method.
func hasJSONMethod(t reflect.Type) bool {
	return implementsAny(t, marshalerToType, marshalerType)
}

var anyMethodCache sync.Map // reflect.Type to bool.

// hasAnyMethod reports whether t, or a pointer to it, has a marshal method
// that stdlib would use in place of base64 or its default encoding.
func hasAnyMethod(t reflect.Type) bool {
	if v, ok := anyMethodCache.Load(t); ok {
		return v.(bool) //nolint:forcetypeassert,errcheck // Only bools are stored.
	}
	has := implementsAny(t, marshalerToType, marshalerType, textAppenderType, textMarshalerType)
	anyMethodCache.Store(t, has)
	return has
}

func implementsAny(t reflect.Type, ifaces ...reflect.Type) bool {
	for _, iface := range ifaces {
		if t.Implements(iface) || (t.Kind() != reflect.Pointer && reflect.PointerTo(t).Implements(iface)) {
			return true
		}
	}
	return false
}
