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
	"time"
)

// A typeMark records that the value encoded at an output offset has a Go
// type with a color of its own. A mark is applied only after verify confirms
// that a string token with the expected path, and text where known, starts
// there. Otherwise the token keeps its plain token color.
type typeMark struct {
	path  jsontext.Pointer
	token []byte // The expected token text, or nil if it cannot be computed.
	color Color
}

// observer holds marshal functions that run after the caller's. Each records
// a mark and declines with errors.ErrUnsupported, so stdlib encodes every
// value exactly as it would without the observer.
type observer struct {
	enc     *jsontext.Encoder
	palette *Palette
	marks   map[int64]typeMark
}

func newObserver(enc *jsontext.Encoder, palette *Palette) *observer {
	return &observer{enc: enc, palette: palette, marks: make(map[int64]typeMark)}
}

// options returns the caller's marshalers, followed by the observer's.
func (o *observer) options() Options {
	caller, _ := stdjson2.GetOption(o.enc.Options(), stdjson2.WithMarshalers)
	return stdjson2.WithMarshalers(stdjson2.JoinMarshalers(
		caller,
		stdjson2.MarshalToFunc(o.observeTime),
		stdjson2.MarshalToFunc(o.observeTextAppender),
		stdjson2.MarshalToFunc(o.observeTextMarshaler),
		stdjson2.MarshalToFunc(o.observeBytes),
	))
}

func (o *observer) observeTime(active *jsontext.Encoder, t time.Time) error {
	if token, err := t.MarshalJSON(); err == nil {
		o.mark(active, token, o.palette.Time)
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
			// function with a pointer to a copy. So the token must have the
			// method's text. A string that happens to equal it is colored
			// too, with its text unchanged.
			if token, ok := textToken(v); ok {
				o.mark(active, token, color)
			}
			return errors.ErrUnsupported
		}
	}
	// The text comes from user code, so only the token's kind and path are
	// verified, not its text.
	o.mark(active, nil, color)
	return errors.ErrUnsupported
}

// textToken returns the JSON string of v's text method, with default
// escaping. If stdlib escapes it differently, the mark is dropped.
func textToken(v any) ([]byte, bool) {
	var text []byte
	var err error
	switch v := v.(type) {
	case encoding.TextAppender:
		text, err = v.AppendText(nil)
	case encoding.TextMarshaler:
		text, err = v.MarshalText()
	default:
		return nil, false
	}
	if err != nil {
		return nil, false
	}
	token, err := jsontext.AppendQuote(nil, text)
	return token, err == nil
}

// observeBytes marks a byte slice or byte array, including a named one, that
// stdlib encodes as base64. It runs for every value, so it returns early for
// anything else.
func (o *observer) observeBytes(active *jsontext.Encoder, v any) error {
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Pointer && !rv.IsNil() {
		// Stdlib passes a pointer to an addressable value, since the
		// pointer also implements any.
		rv = rv.Elem()
	}
	// Stdlib uses base64 only for elements of type byte itself: a slice of
	// a named byte type is an array of numbers.
	if (rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array) ||
		rv.Type().Elem() != byteType || hasAnyMethod(rv.Type()) {
		return errors.ErrUnsupported
	}
	b := make([]byte, rv.Len())
	reflect.Copy(reflect.ValueOf(b), rv)
	token := make([]byte, base64.StdEncoding.EncodedLen(len(b))+2)
	token[0], token[len(token)-1] = '"', '"'
	base64.StdEncoding.Encode(token[1:], b)
	o.mark(active, token, o.palette.Bytes)
	return errors.ErrUnsupported
}

// mark records a mark for the value about to be encoded on active.
func (o *observer) mark(active *jsontext.Encoder, token []byte, color Color) {
	if active != o.enc {
		return // An encoder that user code created for itself.
	}
	formats, _ := stdjson2.GetOption(active.Options(), func(enabled bool) Options {
		return formatTagOptIn{enabled: enabled}
	})
	if formats {
		// A custom format can produce an empty string that omitempty
		// removes. The next value may then reuse the same offset and path.
		return
	}
	kind, count := active.StackIndex(active.StackDepth())
	if kind == jsontext.KindBeginObject && count%2 == 0 {
		return // Object names take the Key color.
	}
	path := active.StackPointer()
	if kind == jsontext.KindBeginArray {
		if count > 0 {
			path = path.Parent() // The encoder points at the previous element.
		}
		path = path.AppendToken(strconv.FormatInt(count, 10))
	}
	o.marks[active.OutputOffset()] = typeMark{path: path, token: token, color: color}
}

// verify maps the recorded marks to the offsets of the string tokens they
// describe. A mark is dropped unless a string token at its path starts at
// its offset, after punctuation and whitespace only, with the expected text
// where that is known.
var emptyString = []byte(`""`)

func (o *observer) verify(plain []byte) map[int]Color {
	if len(o.marks) == 0 {
		return nil
	}
	dec := jsontext.NewDecoder(bytes.NewReader(plain),
		jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
	starts := make(map[int]Color, len(o.marks))
	for dec.InputOffset() < int64(len(plain)) {
		offset := dec.InputOffset()
		token, err := dec.ReadToken()
		if err != nil {
			return nil // Use token colors if verification cannot finish.
		}
		mark, ok := o.marks[offset]
		if !ok || token.Kind() != jsontext.KindString || dec.StackPointer() != mark.path {
			continue
		}
		end := int(dec.InputOffset())
		raw := bytes.TrimLeft(plain[offset:end], ",: \t\r\n")
		if bytes.Equal(raw, emptyString) {
			// omitempty may have dropped the marked value, and an embedded
			// fallback then written a member with the same name in its place.
			continue
		}
		if mark.token == nil || bytes.Equal(raw, mark.token) {
			starts[end-len(raw)] = mark.color
		}
	}
	return starts
}

var (
	timeType          = reflect.TypeFor[time.Time]()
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

// hasAnyMethod reports whether t, or a pointer to it, has a marshal method
// that stdlib would use in place of base64.
func hasAnyMethod(t reflect.Type) bool {
	return implementsAny(t, marshalerToType, marshalerType, textAppenderType, textMarshalerType)
}

func implementsAny(t reflect.Type, ifaces ...reflect.Type) bool {
	for _, iface := range ifaces {
		if t.Implements(iface) || (t.Kind() != reflect.Pointer && reflect.PointerTo(t).Implements(iface)) {
			return true
		}
	}
	return false
}

// formatTagOptIn lets GetOption query Go 1.27's experimental format support.
type formatTagOptIn struct {
	Options
	enabled bool
}

func (o formatTagOptIn) ExperimentalSupportFormatTag() bool { return o.enabled }
