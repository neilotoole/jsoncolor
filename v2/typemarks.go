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
	"time"
)

// A typeMark records that the value encoded at an output offset has a Go
// type with a color of its own. A mark is applied only after verify confirms
// that a string token in the expected place, with the expected text, starts
// there. Otherwise the token keeps its plain token color.
type typeMark struct {
	depth  int   // The encoder's stack depth.
	length int64 // The length of the value's container, before the value.
	// The path of an object member whose mark omitempty can drop: a text
	// method's, a time's or a byte slice's. It tells apart the member that
	// follows a dropped one with a name of the same length, at the same
	// offset, depth and length. A quoted number or bool is never empty, so
	// it isn't dropped, and an array element is never dropped.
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
// them. They come after the caller's marshalers, which take precedence.
//
// Each function is for a specific type: a function that matched every type
// would make stdlib marshal an empty omitempty field that it otherwise
// omits unseen, which fails or keeps it under the string and format
// options. The types are those that stdlib marshals anyway, as they have
// methods or its own encoders (time.Time, time.Duration, json.Number and
// the text interfaces), or that are never empty (numbers and bools), and
// []byte (see design section 3).
type observer struct {
	enc     *jsontext.Encoder // Stdlib's, which topLevel is given.
	palette *Palette
	caller  *Marshalers
	numbers bool         // Whether to mark numbers and bools, which may be quoted.
	marks   []offsetMark // In increasing order of offset.
	// The total size of the paths recorded, and of the last one, which
	// estimates the next one's.
	pathBytes, lastPath int
}

type offsetMark struct {
	offset int64
	typeMark
}

// options returns the caller's marshalers, then the observer's.
func (o *observer) options() Options {
	ms := []*Marshalers{
		o.caller,
		stdjson2.MarshalToFunc(o.observeTime),
		stdjson2.MarshalToFunc(o.observeTextAppender),
		stdjson2.MarshalToFunc(o.observeTextMarshaler),
		stdjson2.MarshalToFunc(o.observeBytes),
	}
	if o.numbers {
		ms = append(ms,
			observeNumber[int](o), observeNumber[int8](o), observeNumber[int16](o),
			observeNumber[int32](o), observeNumber[int64](o),
			observeNumber[uint](o), observeNumber[uint8](o), observeNumber[uint16](o),
			observeNumber[uint32](o), observeNumber[uint64](o), observeNumber[uintptr](o),
			observeNumber[float32](o), observeNumber[float64](o),
			// The method of json.Number writes the number, quoted under the
			// string option. A time.Duration is a number too, unless a
			// format writes it as text, which checkNumber rejects.
			observeNumber[stdjson.Number](o), observeNumber[time.Duration](o),
			stdjson2.MarshalToFunc(o.observeBool),
		)
	}
	return stdjson2.WithMarshalers(stdjson2.JoinMarshalers(ms...))
}

// topLevel is what a colored call has stdlib encode in place of the value,
// so that its method is given stdlib's encoder before any user code runs.
// It encodes the value on that encoder, with the observer's functions.
// Stdlib's MarshalEncode inside the method behaves as its MarshalWrite.
type topLevel struct {
	obs *observer
	in  any
	err error // The value's error, as stdlib's MarshalWrite returns it.
}

var errTopLevel = errors.New("jsoncolor: the value failed")

func (t *topLevel) MarshalJSONTo(enc *jsontext.Encoder) error {
	t.obs.enc = enc
	if t.err = stdjson2.MarshalEncode(enc, t.in, t.obs.options()); t.err != nil {
		return errTopLevel
	}
	return nil
}

// clearFrom removes the marks at offset or after it. Output only grows, so
// a mark at or past the offset where a value starts was made for output
// that stdlib took back: omitempty encodes a value, then removes it if it
// is empty.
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

// observeBytes marks a byte slice, which stdlib encodes as base64.
func (o *observer) observeBytes(active *jsontext.Encoder, b []byte) error {
	token := make([]byte, base64.StdEncoding.EncodedLen(len(b))+2)
	token[0], token[len(token)-1] = '"', '"'
	base64.StdEncoding.Encode(token[1:], b)
	o.mark(active, typeMark{check: checkExact, token: token, color: o.palette.Bytes})
	return errors.ErrUnsupported
}

// observeNumber returns a function that marks a number of type T, which the
// string option or StringifyNumbers may quote. verify applies the mark only
// to a quoted number.
func observeNumber[T any](o *observer) *Marshalers {
	return stdjson2.MarshalToFunc(func(active *jsontext.Encoder, _ T) error {
		o.mark(active, typeMark{check: checkNumber, color: o.palette.Number})
		return errors.ErrUnsupported
	})
}

func (o *observer) observeBool(active *jsontext.Encoder, _ bool) error {
	o.mark(active, typeMark{check: checkBool, color: o.palette.Bool})
	return errors.ErrUnsupported
}

// A mark records a path only while the total size of the paths recorded
// stays within pathBudget times the output offset, plus pathSlack, as
// getting a path takes time in proportion to its size. A mark that needs a
// path and can't have one isn't recorded: its value gets the token color,
// rather than risk a dropped value's type color going to another value.
var (
	pathBudget int64 = 8
	pathSlack  int64 = 64 << 10
)

// mark records m for the value about to be encoded on active. A value in
// object name position is a key, which takes the Key color.
func (o *observer) mark(active *jsontext.Encoder, m typeMark) {
	if active != o.enc {
		return // An encoder that user code created for itself.
	}
	m.depth = active.StackDepth()
	kind, length := active.StackIndex(m.depth)
	if kind == jsontext.KindBeginObject && length%2 == 0 {
		return
	}
	m.length = length
	offset := active.OutputOffset()
	o.clearFrom(offset)
	if kind == jsontext.KindBeginObject && (m.check == checkNone || m.check == checkExact) {
		// The size of the last path estimates this one's.
		if int64(o.pathBytes+o.lastPath) > pathBudget*offset+pathSlack {
			return
		}
		m.path = active.StackPointer()
		o.lastPath = len(m.path)
		o.pathBytes += o.lastPath
	}
	o.marks = append(o.marks, offsetMark{offset, m})
}

// verify maps the recorded marks to the offsets of the string tokens they
// describe. A mark is dropped unless a string token in its place starts at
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
		if !ok || token.Kind() != jsontext.KindString || dec.StackDepth() != mark.depth {
			continue
		}
		if _, length := dec.StackIndex(mark.depth); length != mark.length+1 ||
			mark.path != "" && dec.StackPointer() != mark.path {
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

func implementsAny(t reflect.Type, ifaces ...reflect.Type) bool {
	for _, iface := range ifaces {
		if t.Implements(iface) || (t.Kind() != reflect.Pointer && reflect.PointerTo(t).Implements(iface)) {
			return true
		}
	}
	return false
}
