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

// observer holds marshal functions that record marks and decline with
// errors.ErrUnsupported, so stdlib encodes every value as it would without
// them. observeAny runs ahead of the caller's marshalers and the rest after.
type observer struct {
	enc     *jsontext.Encoder
	palette *Palette
	marks   []offsetMark // In increasing order of offset.
}

type offsetMark struct {
	offset int64
	typeMark
}

func newObserver(enc *jsontext.Encoder, palette *Palette) *observer {
	return &observer{enc: enc, palette: palette}
}

// options returns observeAny, then the caller's marshalers, then the rest
// of the observer's. observeAny only declines, so the caller's still take
// precedence.
func (o *observer) options() Options {
	caller, _ := stdjson2.GetOption(o.enc.Options(), stdjson2.WithMarshalers)
	return stdjson2.WithMarshalers(stdjson2.JoinMarshalers(
		stdjson2.MarshalToFunc(o.observeAny),
		caller,
		stdjson2.MarshalToFunc(o.observeTime),
		stdjson2.MarshalToFunc(o.observeTextAppender),
		stdjson2.MarshalToFunc(o.observeTextMarshaler),
		stdjson2.MarshalToFunc(o.observeBytes),
	))
}

// observeAny runs first for every value, even one a caller's marshaler
// encodes. Output only grows, so a mark at or past the offset where a value
// starts was made for output that stdlib took back: omitempty encodes a
// value, then removes it if it is empty, and an embedded fallback may then
// write a member with the same name in its place. Those marks are cleared.
// Marks for this value are made again by the functions after this one.
func (o *observer) observeAny(active *jsontext.Encoder, _ any) error {
	if active == o.enc {
		o.clearFrom(active.OutputOffset())
	}
	return errors.ErrUnsupported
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
			// function. Whether it calls the method can't be told from here
			// without calling it, so the value keeps the String color.
			return errors.ErrUnsupported
		}
	}
	// The text comes from user code, so only the token's kind and path are
	// verified, not its text.
	o.mark(active, nil, color)
	return errors.ErrUnsupported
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
	if (rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array) ||
		rv.Type().Elem().Kind() != reflect.Uint8 ||
		hasAnyMethod(rv.Type()) || hasAnyMethod(rv.Type().Elem()) {
		return errors.ErrUnsupported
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
		return errors.ErrUnsupported // An array of numbers.
	}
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
	if offset, path, ok := o.location(active); ok {
		o.clearFrom(offset)
		o.marks = append(o.marks, offsetMark{offset, typeMark{path: path, token: token, color: color}})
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
