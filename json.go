package jsoncolor

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"runtime"
	"sync"
	"unsafe"
)

// Delim is documented at https://golang.org/pkg/encoding/json/#Delim
type Delim = json.Delim

// InvalidUnmarshalError is documented at https://golang.org/pkg/encoding/json/#InvalidUnmarshalError
type InvalidUnmarshalError = json.InvalidUnmarshalError

// Marshaler is documented at https://golang.org/pkg/encoding/json/#Marshaler
type Marshaler = json.Marshaler

// MarshalerError is documented at https://golang.org/pkg/encoding/json/#MarshalerError
type MarshalerError = json.MarshalerError

// Number is documented at https://golang.org/pkg/encoding/json/#Number
type Number = json.Number

// RawMessage is documented at https://golang.org/pkg/encoding/json/#RawMessage
type RawMessage = json.RawMessage

// A SyntaxError is a description of a JSON syntax error.
type SyntaxError = json.SyntaxError

// Token is documented at https://golang.org/pkg/encoding/json/#Token
type Token = json.Token

// UnmarshalTypeError is documented at https://golang.org/pkg/encoding/json/#UnmarshalTypeError
type UnmarshalTypeError = json.UnmarshalTypeError

// Unmarshaler is documented at https://golang.org/pkg/encoding/json/#Unmarshaler
type Unmarshaler = json.Unmarshaler

// UnsupportedTypeError is documented at https://golang.org/pkg/encoding/json/#UnsupportedTypeError
type UnsupportedTypeError = json.UnsupportedTypeError

// UnsupportedValueError is documented at https://golang.org/pkg/encoding/json/#UnsupportedValueError
type UnsupportedValueError = json.UnsupportedValueError

// AppendFlags is a type used to represent configuration options that can be
// applied when formatting json output.
type AppendFlags int

// writableCopy is an internal AppendFlags bit, never set by callers: the
// value being encoded lives in a private, writable heap copy, so a struct
// needing one for a pointer-receiver IsZero (structType.encodeCopy) need
// not copy itself again. It is set where such a copy is made, and for map
// values, which reflect copies out of the map. It is cleared wherever a
// value may not be in such a copy: in Append, in appendValue (a value
// held in an interface), and in constructInlineValueEncodeFunc (a
// pointer-shaped value passed in a stack slot).
const writableCopy AppendFlags = 1 << 30

const (
	// EscapeHTML is a formatting flag used to to escape HTML in json strings.
	EscapeHTML AppendFlags = 1 << iota

	// SortMapKeys is formatting flag used to enable sorting of map keys when
	// encoding JSON (this matches the behavior of the standard encoding/json
	// package).
	SortMapKeys

	// TrustRawMessage is a performance optimization flag to skip value
	// checking of raw messages. It should only be used if the values are
	// known to be valid json (e.g., they were created by json.Unmarshal).
	// A trusted message that turns out not to be valid JSON is written
	// without colors, but U+2028 and U+2029 are still escaped wherever
	// they are, and with EscapeHTML, <, > and & in what look like its
	// strings.
	TrustRawMessage
)

// ParseFlags is a type used to represent configuration options that can be
// applied when parsing json input.
//
// Bits 16 to 30 hold the decoder's own state (see decodeInternalFlags),
// which Parse ignores in the flags it's given, so new flags go below them.
type ParseFlags int

const (
	// DisallowUnknownFields is a parsing flag used to prevent decoding of
	// objects to Go struct values when a field of the input does not match
	// with any of the struct fields.
	DisallowUnknownFields ParseFlags = 1 << iota

	// UseNumber is a parsing flag used to load numeric values as Number
	// instead of float64.
	UseNumber

	// DontCopyString is a parsing flag used to provide zero-copy support when
	// loading string values from a json payload. It is not always possible to
	// avoid dynamic memory allocations, for example when a string is escaped in
	// the json data a new buffer has to be allocated, but when the `wire` value
	// can be used as content of a Go value the decoder will simply point into
	// the input buffer.
	DontCopyString

	// DontCopyNumber is a parsing flag used to provide zero-copy support when
	// loading Number values (see DontCopyString and DontCopyRawMessage).
	DontCopyNumber

	// DontCopyRawMessage is a parsing flag used to provide zero-copy support
	// when loading RawMessage values from a json payload. When used, the
	// RawMessage values will not be allocated into new memory buffers and
	// will instead point directly to the area of the input buffer where the
	// value was found. Its capacity is its length, so that appending to it
	// at its full length allocates, and doesn't write over the input after
	// it. To a catch-all RawMessage (`json:",embed"`), jsoncolor appends
	// the members it collects, as encoding/json does: it doesn't point into
	// the input, unless the field already did.
	DontCopyRawMessage

	// DontMatchCaseInsensitiveStructFields is a parsing flag used to prevent
	// matching fields in a case-insensitive way. This can prevent degrading
	// performance on case conversions, and can also act as a stricter decoding
	// mode.
	DontMatchCaseInsensitiveStructFields

	// ZeroCopy is a parsing flag that combines all the copy optimizations
	// available in the package.
	//
	// The zero-copy optimizations are better used in request-handler style
	// code where none of the values are retained after the handler returns.
	// The values it doesn't copy share the memory of the input, so they
	// change if it does; with a Decoder, the input is its buffer, which its
	// next Decode, Token or More may reuse (see Decoder.ZeroCopy).
	ZeroCopy = DontCopyString | DontCopyNumber | DontCopyRawMessage
)

// Append acts like Marshal but appends the json representation to b instead of
// always reallocating a new slice.
//
// The output is written to b's spare capacity, b[len(b):cap(b)]. A
// RawMessage, or the output of a MarshalJSON method, that lies there is
// copied before it is written, so a RawMessage passed as x itself can share
// b's memory. Other memory x refers to should not: earlier output can
// overwrite it before it is read.
//
// The indentr argument controls indentation. Pass nil for compact output, or
// construct an [Indenter] via [NewIndenter] to indent the output. The clrs
// argument may be nil to disable colorization.
func Append(b []byte, x interface{}, flags AppendFlags, clrs *Palette, indentr *Indenter) ([]byte, error) {
	if !colorsPunc(clrs) {
		return appendTop(b, x, flags, clrs, nil, indentr)
	}
	punc := puncMarksPool.Get().(*puncMarks) //nolint:errcheck
	b, err := appendTop(b, x, flags, clrs, punc.use(clrs), indentr)
	puncMarksPool.Put(punc)
	return b, err
}

// appendTop is Append, given also the punctuation marks as clrs colors them,
// or nil if it doesn't (see colorsPunc).
func appendTop(b []byte, x interface{}, flags AppendFlags, clrs *Palette, punc *puncMarks, indentr *Indenter) ([]byte, error) {
	if x == nil {
		return appendNull(b, clrs), nil
	}

	// The body of appendValue, inlined by hand: Append is called once per
	// value marshaled, and the extra call shows on small values.
	start := len(b)
	t := reflect.TypeOf(x)
	p := (*iface)(unsafe.Pointer(&x)).ptr
	cache := cacheLoad()
	c, found := cache[typeid(t)]
	if !found {
		c = constructCachedCodec(t, cache)
	}
	// The encoder's own state, including writableCopy: x's memory, an
	// interface's data, may not be writable, whatever the caller (or a
	// re-entrant call from inside an encoding) says.
	flags &^= internalFlags
	b, err := c.encode(encoder{flags: flags, clrs: clrs, punc: punc, indentr: indentr}, b, p)
	runtime.KeepAlive(x)
	if err != nil {
		if indentr != nil {
			// A failed encode can return from inside a push/pop pair,
			// leaving the Indenter at a stale depth that would poison later
			// calls, since Encoder.Encode reuses its Indenter. Every caller
			// enters Append at depth zero, so zeroing here leaves it clean.
			// See issue #58.
			indentr.depth = 0
		}
		err = finishError(err, start, clrs, indentr)
	}
	return b, err
}

// appendValue is the body of Append, which the encoders call for the
// values they encode through interfaces, passing their own encoder so that
// its depth carries over. Errors that encoding/json reports
// with their position in the output (keyNameError, depthError) are left for
// the outermost Append to complete.
func appendValue(b []byte, x interface{}, e encoder) ([]byte, error) {
	if x == nil {
		// Special case for nil values because it makes the rest of the code
		// simpler to assume that it won't be seeing nil pointers.
		return appendNull(b, e.clrs), nil
	}

	t := reflect.TypeOf(x)
	p := (*iface)(unsafe.Pointer(&x)).ptr

	cache := cacheLoad()
	c, found := cache[typeid(t)]

	if !found {
		c = constructCachedCodec(t, cache)
	}

	// x's memory, an interface's data, is not a writable copy, even if the
	// value holding the interface is. (A type that needs a copy for IsZero
	// gets one from its cached codec anyway, see constructCachedCodec; this
	// keeps the flag true should that check ever miss one.)
	e.flags &^= writableCopy
	b, err := c.encode(e, b, p)
	runtime.KeepAlive(x)
	return b, err
}

// Compact is documented at https://golang.org/pkg/encoding/json/#Compact
func Compact(dst *bytes.Buffer, src []byte) error {
	return json.Compact(dst, src)
}

// HTMLEscape is documented at https://golang.org/pkg/encoding/json/#HTMLEscape
func HTMLEscape(dst *bytes.Buffer, src []byte) {
	json.HTMLEscape(dst, src)
}

// Indent is documented at https://golang.org/pkg/encoding/json/#Indent
func Indent(dst *bytes.Buffer, src []byte, prefix, indent string) error {
	return json.Indent(dst, src, prefix, indent)
}

// Marshal is documented at https://golang.org/pkg/encoding/json/#Marshal
func Marshal(x interface{}) ([]byte, error) {
	return marshalPooled(x, nil)
}

// MarshalIndent is documented at https://golang.org/pkg/encoding/json/#MarshalIndent
//
// Indentation is performed inline by the encoder, in the same single pass
// as Encoder.SetIndent, rather than by marshaling compact output and
// re-indenting it. The Indenter is constructed directly instead of via
// NewIndenter so that an empty prefix and indent leave it enabled:
// encoding/json.MarshalIndent still breaks lines in that case, whereas
// Encoder.SetIndent("", "") disables indentation.
func MarshalIndent(x interface{}, prefix, indent string) ([]byte, error) {
	return marshalPooled(x, &Indenter{prefix: prefix, indent: indent})
}

// marshalPooled is the shared body of Marshal and MarshalIndent: encode x into a
// pooled buffer with the package-level flags, then return a copy.
func marshalPooled(x interface{}, indentr *Indenter) ([]byte, error) {
	var err error
	buf := encoderBufferPool.Get().(*encoderBuffer) //nolint:errcheck

	if buf.data, err = appendTop(buf.data[:0], x, EscapeHTML|SortMapKeys, nil, nil, indentr); err != nil {
		return nil, err
	}

	b := make([]byte, len(buf.data))
	copy(b, buf.data)
	encoderBufferPool.Put(buf)
	return b, nil
}

// Unmarshal is documented at https://golang.org/pkg/encoding/json/#Unmarshal
func Unmarshal(b []byte, x interface{}) error {
	r, err := parseChecked(b, x, 0, true, true)
	if err == nil && len(r) != 0 {
		// Input after the value, which the check of the whole input
		// reports, as encoding/json does.
		return unmarshalSyntaxError(b)
	}
	return err
}

// validTarget reports whether x, a decoding target, is a non-nil pointer.
func validTarget(x interface{}) bool {
	t := reflect.TypeOf(x)
	return t != nil && t.Kind() == reflect.Pointer && (*iface)(unsafe.Pointer(&x)).ptr != nil
}

// Parse behaves like Unmarshal but the caller can pass a set of flags to
// configure the parsing behavior.
func Parse(b []byte, x interface{}, flags ParseFlags) ([]byte, error) {
	return parseChecked(b, x, flags, false, false)
}

// parseChecked is Parse, and Unmarshal but for input after the value. When
// decoding fails, it checks the input as encoding/json does before decoding
// it: all of it if whole is set, as for Unmarshal, and otherwise the value
// only, as for Parse, which leaves what follows as the rest. The input is
// scanned only then, once. bounded is set if b is the value alone, as for
// a Decoder, or whole is: then an UnmarshalJSONFrom method's decoder needn't
// find where the value ends (see docDecoder).
func parseChecked(b []byte, x interface{}, flags ParseFlags, whole, bounded bool) ([]byte, error) {
	r, err := parse(b, x, flags&^decodeInternalFlags, bounded)
	if err == nil {
		return r, nil
	}
	// As in encoding/json (Go 1.27), a target that isn't a non-nil pointer
	// is reported before the input's syntax. An *InvalidUnmarshalError for
	// a valid target came from decoding, such as from an UnmarshalJSON
	// method, and a syntax error goes first, as for any other error.
	if _, invalid := err.(*InvalidUnmarshalError); invalid && !validTarget(x) { //nolint:errorlint // only Parse's own, never wrapped, matters
		return r, err
	}
	// A syntax error, which the check finds first, and a value nested too
	// deeply, are reported over an error from decoding, with
	// encoding/json's message and offset (#116): for Unmarshal anywhere in
	// the input, input after the value included. A decoding method's own
	// *SyntaxError is in a *methodError, and stands, as any other error
	// does if the input is valid.
	// end is where the input checked ends: all of it for Unmarshal, and
	// the value for Parse, as for a Decoder, whose values Parse decodes.
	end := len(b)
	if whole {
		if serr := unmarshalSyntaxError(b); serr != nil {
			return r, serr
		}
	} else {
		n, serr := scanSyntax(b, skipJSONSpace(b, 0), 1, maxDepth)
		if serr != nil {
			return r, serr.decodeSyntaxError(0)
		}
		end = n
	}
	if e, ok := err.(*stopError); ok { //nolint:errorlint // internal type, never wrapped
		err = e.err
	}
	err = finishTypeErrorPath(err, reflect.TypeOf(x), b, 0)
	if e, ok := err.(*methodError); ok { //nolint:errorlint // internal type, never wrapped
		if e.atEnd {
			// io.EOF from a method: encoding/json gives the end of the
			// input checked as the offset, which only here is known (see
			// methodErr): of all of it for Unmarshal, with any whitespace
			// after the value, and of the value for a Decoder.
			if se, ok := e.err.(*SyntaxError); ok { //nolint:errorlint // jsoncolor's own, never wrapped
				se.Offset = int64(end)
			}
		}
		err = e.err
		if e.returned {
			if conv := methodSemanticError(x, err, flags); conv != nil {
				err = conv
			}
		}
	}
	return r, depthSyntaxError(b, 0, err)
}

// parse is Parse, but returns an error from a value's decoding method in a
// *methodError, for a decoder to return as it is. whole is set if b is the
// whole of the input, as for Unmarshal, rather than a value that input may
// follow, as for Parse.
func parse(b []byte, x interface{}, flags ParseFlags, whole bool) ([]byte, error) {
	return decoder{flags: flags}.parse(b, x, true, whole)
}

// parse decodes b into the value x points to, as the package-level parse
// does, with d's state. root is set for the input a decode started with,
// whose offsets an UnmarshalJSONFrom method's decoder has: only then is a
// docDecoder made for it, if d has none and the value may need one, of
// the whole of b if whole is set, and else of its first value. A value
// parsed within the input, as through an interface, shares d's.
func (d decoder) parse(b []byte, x interface{}, root, whole bool) ([]byte, error) {
	t := reflect.TypeOf(x)
	p := (*iface)(unsafe.Pointer(&x)).ptr

	if t == nil || p == nil || t.Kind() != reflect.Pointer {
		// As in encoding/json (Go 1.27), the target is checked before the
		// input's syntax. The input after the value, if it's valid, is
		// still returned.
		_, r, _ := parseValue(skipSpaces(b))
		return skipSpaces(r), &InvalidUnmarshalError{Type: t}
	}
	t = t.Elem()

	cache := cacheLoad()
	c, found := cache[typeid(t)]

	if !found {
		c = constructCachedCodec(t, cache)
	}

	// A nil root interface decodes to fresh JSON values, so it cannot
	// lead to a method on a pointer that the interface already holds.
	if root && d.doc == nil && c.from != noUnmarshalerFrom &&
		(t.Kind() != reflect.Interface || !reflect.NewAt(t, p).Elem().IsNil()) {
		d.doc = newDocDecoder(b, whole, c.from == fromConcreteType)
	}
	v := skipSpaces(b)
	r, err := c.decode(d, v, p)
	if err != nil {
		// An *UnmarshalTypeError for the value itself, not one nested in
		// it, has no object or array to record the input its Offset is at
		// (see typeErrorAt), or its type (see typedError).
		err = typeErrorAt(typedError(err, t), errorAt(v, r))
	}
	return skipSpaces(r), err
}

// Valid is documented at https://golang.org/pkg/encoding/json/#Valid
func Valid(data []byte) bool {
	_, data, err := parseValue(skipSpaces(data))
	if err != nil {
		return false
	}
	return len(skipSpaces(data)) == 0
}

// Decoder is documented at https://golang.org/pkg/encoding/json/#Decoder
type Decoder struct {
	reader io.Reader
	buffer []byte
	remain []byte
	flags  ParseFlags

	// err is returned by every later call but More, as in encoding/json: an
	// error from Decode, other than one from decoding the value into its
	// target, or from More.
	err error

	// rerr is the reader's error in the current call, which ends its
	// input. As in encoding/json, it isn't kept for the next call, which
	// reads again: a reader such as a terminal's may return io.EOF, then
	// more input. Within a call, an io.EOF that ends a number in a value
	// is read past too (see readValue).
	rerr error

	// valueEnd is the input offset just past the last value or token read,
	// which InputOffset reports. remain starts there, so that Buffered does
	// too, as in encoding/json: the whitespace after a value is skipped
	// only once the next value has been read. Unlike encoding/json,
	// whitespace that fills the buffer is dropped before it's refilled, so
	// that a long run of it doesn't grow the buffer; dropped counts it.
	valueEnd, dropped int64

	// delim is a comma or colon before the next token, at offset delimAt,
	// that has been dropped with the whitespace after it, which filled the
	// buffer, or 0: next checks it, and InputOffset and Buffered count it,
	// as if it were still in remain.
	delim   byte
	delimAt int64

	// tokens are the objects and arrays that Token has read into, which
	// aren't closed yet, the innermost last (see token.go).
	tokens []tokenState

	// hadPeeked reports that More was called, and hadEOF that Token
	// returned io.EOF, since the last value or token was read: as in
	// encoding/json, InputOffset then counts the whitespace after it.
	hadPeeked, hadEOF bool
}

// NewDecoder is documented at https://golang.org/pkg/encoding/json/#NewDecoder
func NewDecoder(r io.Reader) *Decoder { return &Decoder{reader: r} }

// Buffered is documented at https://golang.org/pkg/encoding/json/#Decoder.Buffered
//
// Unlike encoding/json's, the reader it returns isn't always a
// *bytes.Reader: not when a comma or colon still to be read has been
// dropped with a run of whitespace after it that filled the buffer.
func (dec *Decoder) Buffered() io.Reader {
	if dec.delim != 0 {
		// The comma or colon still to be read, which has been dropped
		// with the whitespace after it (see delim), goes first, so that
		// what's buffered, and the rest of the input, go on from where the
		// Decoder is. remain isn't copied: it may hold much of a value.
		return io.MultiReader(bytes.NewReader([]byte{dec.delim}), bytes.NewReader(dec.remain))
	}
	return bytes.NewReader(dec.remain)
}

// Decode is documented at https://golang.org/pkg/encoding/json/#Decoder.Decode
func (dec *Decoder) Decode(v interface{}) error {
	if dec.err != nil {
		return dec.err
	}
	dec.rerr = nil
	raw, err := dec.readNextValue()
	if err != nil {
		// As in encoding/json, whose Decode reports the input ending
		// partway through a value so. It goes by the error's message, so a
		// reader's error with that message becomes io.ErrUnexpectedEOF too.
		if err.Error() == errUnexpectedEnd {
			err = io.ErrUnexpectedEOF
		}
		dec.err = err
		return err
	}
	dec.hadPeeked, dec.hadEOF = false, false
	// Parse, of raw, which holds only the value.
	_, err = parseChecked(raw, v, dec.flags, false, true)
	return err
}

const (
	minBufferSize = 32768
	minReadSize   = 4096
)

// errNeedMore makes readValue read more input before taking a number that
// ends at the end of its buffer. It's never returned.
var errNeedMore = errors.New("json: need more input")

func isNumberStart(c byte) bool {
	return c == '-' || '0' <= c && c <= '9'
}

// offsetAt returns the input offset of remain[i].
func (dec *Decoder) offsetAt(i int) int64 {
	return dec.valueEnd + dec.dropped + int64(i)
}

// advance moves past remain[:i], a value or token just read.
func (dec *Decoder) advance(i int) {
	dec.valueEnd = dec.offsetAt(i)
	dec.dropped = 0
	dec.delim = 0
	dec.remain = dec.remain[i:]
}

// skipSpace returns the offset in remain of the first byte from i that
// isn't whitespace, reading more input as needed, and false if the input
// ends first. remain[:i] is whitespace too, but for a comma or colon at
// remain[*delim], if delim isn't nil. Whitespace that fills the buffer,
// with any comma or colon in it, is dropped when more must be read (see
// valueEnd). If the comma or colon and the whitespace after it don't fill
// it, only the whitespace before it is dropped, and *delim is moved with
// remain; otherwise the comma or colon is dropped too, which dec.delim
// then records, and *delim is -1.
func (dec *Decoder) skipSpace(i int, delim *int) (int, bool) {
	for {
		for i < len(dec.remain) && spaceTable[dec.remain[i]] {
			i++
		}
		if i < len(dec.remain) {
			return i, true
		}
		if dec.rerr != nil {
			return i, false
		}
		// Keep small whitespace prefixes for Buffered even across short
		// reads.
		switch {
		case len(dec.remain) < minBufferSize:
		case delim != nil && *delim > 0 && len(dec.remain)-*delim < minBufferSize:
			d := *delim
			dec.dropped += int64(d)
			dec.remain = dec.remain[d:]
			i -= d
			*delim = 0
		default:
			if delim != nil && *delim >= 0 {
				dec.delim, dec.delimAt = dec.remain[*delim], dec.offsetAt(*delim)
				*delim = -1
			}
			dec.dropped += int64(len(dec.remain))
			dec.remain = nil
			i = 0
		}
		dec.fill()
	}
}

// fill reads more input after remain, setting rerr if the reader returns
// an error without any input. As in encoding/json, an error that comes with
// input is dropped: a reader returns it again on the next read.
func (dec *Decoder) fill() {
	switch {
	case dec.buffer == nil:
		dec.buffer = make([]byte, 0, minBufferSize)
	case cap(dec.remain) == cap(dec.buffer):
		// remain already starts the buffer, as it does after the first
		// refill for a value: there's nothing to move.
		dec.buffer = dec.remain
		dec.remain = nil
	default:
		dec.buffer = dec.buffer[:copy(dec.buffer[:cap(dec.buffer)], dec.remain)]
		dec.remain = nil
	}

	if (cap(dec.buffer) - len(dec.buffer)) < minReadSize {
		buf := make([]byte, len(dec.buffer), 2*cap(dec.buffer))
		copy(buf, dec.buffer)
		dec.buffer = buf
	}

	n, err := dec.reader.Read(dec.buffer[len(dec.buffer):cap(dec.buffer)])
	if n > 0 {
		dec.buffer = dec.buffer[:len(dec.buffer)+n]
		err = nil
	}
	dec.remain = dec.buffer
	dec.rerr = err
}

// readValue reads the JSON value at remain[start:], which isn't whitespace,
// within depth objects and arrays, and returns it and the offset in remain
// just past it. It is optimized for the "one JSON value per line" case.
//
// An io.EOF from the reader ends the input, but for a number that ends at
// the end of the buffer partway through the value: as in encoding/json,
// that ends the number, and the value is read on, so that a reader such as
// a terminal's may return io.EOF and then the rest of it.
func (dec *Decoder) readValue(start, depth int) (v []byte, end int, err error) {
	var r []byte
	scan := valueScan{depth: depth}

	// ended is where in the value an io.EOF ended a number, as num was, or
	// -1: the input after it can't go on the number.
	ended, num := -1, uint8(0)

	for {
		rest := dec.remain[start:]
		if ended >= 0 && ended < len(rest) {
			if numNext(num, rest[ended]) != numEnded {
				// encoding/json reports the byte after the number where
				// the object or array needs a comma or its end.
				return nil, 0, endedNumberError(rest, ended, scan.stack, dec.offsetAt(start))
			}
			ended = -1
		}
		if dec.rerr != nil || scan.ready(rest) {
			v, r, err = parseValueAt(rest, depth)
			// A number that ends at the end of the buffer may go on in the
			// input not yet read, so it's taken only at the end of the
			// input: when the reader returned io.EOF itself, as in
			// encoding/json. With any other error from the reader, the
			// number may have been cut short, and the error is returned
			// instead. Any other value is complete when its last byte is.
			if err == nil && len(r) == 0 && dec.rerr != io.EOF && isNumberStart(v[0]) { //nolint:errorlint // only io.EOF itself ends the input
				err = errNeedMore
			}
			if err == nil {
				return v, start + len(v), nil
			}
			if len(r) != 0 {
				// Parsing of the next JSON value stopped at a position other
				// than the end of the input buffer, which indicaates that a
				// syntax error was encountered. A value nested too deeply
				// is reported at its offset in the stream, as in
				// encoding/json.
				base := dec.offsetAt(start)
				if !isDecodeDepthError(err) {
					// With encoding/json's message and offset (#116), from
					// the input read so far: a character or an escape that
					// the end of a read cuts short is named as far as it
					// goes, as encoding/json does at the ends of its own
					// buffer, without waiting for more input (#114).
					if serr := dec.valueError(rest, depth); serr != nil {
						return nil, 0, serr.decodeSyntaxError(base)
					}
				}
				return nil, 0, depthSyntaxError(rest, base, err)
			}
		}

		switch {
		case dec.rerr == nil:
		case dec.rerr != io.EOF: //nolint:errorlint // only io.EOF itself ends the input
			// Any other error, even one that wraps io.EOF, is the
			// reader's, returned as it is, as in encoding/json.
			return nil, 0, dec.rerr
		case scan.endsInNumber(rest):
			// The io.EOF ends the number, and the value is read on.
			ended, num = len(rest), scan.num
			scan.endNumber()
			dec.rerr = nil
		default:
			return nil, 0, &streamEndError{offset: dec.offsetAt(len(dec.remain))}
		}
		dec.fill()
	}
}

// valueScan follows the syntax of a JSON value as a Decoder reads it, so
// that readValue parses the value only when that can tell it something: when
// the value is complete, when its input has a byte that can't be valid where
// it is, or when its input has grown 64-fold since the last parse. Parsing
// it again after every read instead would make reading a large value in
// small pieces quadratic. valueScan scans only the input that's new since
// its last call, and finds a syntax error at the byte where the parser
// would, so a Decoder on a stream that stops partway through an invalid
// value reports the error without waiting for more input.
//
// The growth check is a safety net, which bounds the input buffered if the
// parser ever finds an error where valueScan doesn't, and the parses if the
// parser ever asks for more input where valueScan finds an error: tests
// check that they agree. With growth of 64 rather than 4, the partial parses
// that the check adds come to at most 64/63 of the value's size rather than
// 4/3, and usually far less: decoding codeJSON in pieces took a tenth to a
// fifth less time. The check divides rather than multiplies, so that it
// can't overflow.
type valueScan struct {
	depth  int    // the objects and arrays the value is in
	n      int    // bytes of the value scanned
	parsed int    // bytes of the value when it was last parsed
	stack  []byte // the objects and arrays open: '{' or '['
	lit    string // the rest of a literal being read
	state  uint8  // what may come next, between tokens
	tok    uint8  // the token being read
	num    uint8  // the state of a number being read
	hex    uint8  // hex digits still to come in a \u escape
	esc    bool   // after a backslash in a string
	bad    bool   // seen a byte that can't be valid
}

// What may come next between tokens, for valueScan.
const (
	stValue        = iota // a value
	stValueOrClose        // a value, or the ] of an empty array
	stKeyOrClose          // a key, or the } of an empty object
	stKey                 // a key
	stColon               // the colon after a key
	stCommaOrClose        // a comma, or the close of the object or array
	stDone                // nothing: the value is complete
)

// The tokens that valueScan reads.
const (
	tokNone    = iota // between tokens
	tokString         // a string that's a value
	tokKey            // a string that's an object's key
	tokNumber         // a number
	tokLiteral        // true, false or null
)

// ready reports whether readValue should parse b, the value's input so far:
// the same bytes as at the last call, and any that a read has added since.
func (s *valueScan) ready(b []byte) bool {
	// The growth check goes first: it's true on the first call, so a
	// value already in the buffer, perhaps among many others, is parsed
	// without being scanned.
	if len(b)/64 >= s.parsed || s.scan(b) {
		s.parsed = len(b)
		return true
	}
	return false
}

// scan scans b from where the last call stopped. It reports whether the
// value is now complete, or b has a byte that can't be valid where it is.
// A top-level number is complete at the byte after it, which can't go on
// it. Only the first syntax error is reported: after it, scan stops.
//
// It's one function, not a method per token, because it's the Decoder's
// hot loop: with a method per token, scanning codeJSON took a fifth longer.
func (s *valueScan) scan(b []byte) bool { //nolint:gocognit,gocyclo,cyclop,funlen // see above
	if s.bad || s.state == stDone {
		s.n = len(b)
		return false
	}
	found := false
	i := s.n
scan:
	for i < len(b) {
		switch s.tok {
		case tokString, tokKey:
			// Skip the bytes that matter only as part of the string, eight
			// at a time while there are that many; those of an escape
			// matter.
			if !s.esc && s.hex == 0 {
				for i+8 <= len(b) && !hasStringSpecial(binary.LittleEndian.Uint64(b[i:])) {
					i += 8
				}
				for i < len(b) && strPlain[b[i]] {
					i++
				}
				if i == len(b) {
					break scan
				}
			}
			c := b[i]
			i++
			switch {
			case s.hex > 0:
				s.hex--
				if !isHexDigit(c) {
					found = s.invalid()
					break scan
				}
			case s.esc:
				s.esc = false
				switch c {
				case 'u':
					s.hex = 4
				case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
				default:
					found = s.invalid()
					break scan
				}
			case c == '\\':
				s.esc = true
			case c == '"':
				if s.tok == tokKey {
					s.tok, s.state = tokNone, stColon
				} else if s.endValue() {
					found = true
					break scan
				}
			default: // a control character
				found = s.invalid()
				break scan
			}
			continue

		case tokNumber:
			if s.num == numInt || s.num == numFrac || s.num == numExp {
				for i < len(b) && '0' <= b[i] && b[i] <= '9' {
					i++
				}
				if i == len(b) {
					break scan
				}
			}
			if next := numNext(s.num, b[i]); next != numEnded {
				s.num = next
				i++
				continue
			}
			// b[i] can't go on the number: the number ends before it,
			// and b[i] is read again after it.
			switch s.num {
			case numZero, numInt, numFrac, numExp:
			default:
				found = s.invalid()
				break scan
			}
			if s.endValue() {
				found = true
				break scan
			}
			continue

		case tokLiteral:
			if b[i] != s.lit[0] {
				found = s.invalid()
				break scan
			}
			i++
			if s.lit = s.lit[1:]; s.lit == "" && s.endValue() {
				found = true
				break scan
			}
			continue
		}

		for i < len(b) && spaceTable[b[i]] {
			i++
		}
		if i == len(b) {
			break
		}
		c := b[i]
		i++
		value := s.state <= stValueOrClose // stValue or stValueOrClose
		switch c {
		case '"':
			switch {
			case value:
				s.tok = tokString
			case s.state == stKeyOrClose || s.state == stKey:
				s.tok = tokKey
			default:
				found = s.invalid()
				break scan
			}
		case ',':
			switch {
			case s.state != stCommaOrClose:
				found = s.invalid()
				break scan
			case s.stack[len(s.stack)-1] == '{':
				s.state = stKey
			default:
				s.state = stValue
			}
		case ':':
			if s.state != stColon {
				found = s.invalid()
				break scan
			}
			s.state = stValue
		case '{', '[':
			if !value {
				found = s.invalid()
				break scan
			}
			s.stack = append(s.stack, c)
			if s.depth+len(s.stack) > maxDepth {
				// The parser fails here, without the rest of the value, as
				// encoding/json does: on a stream that stops here, waiting
				// for more input would wait for nothing.
				found = s.invalid()
				break scan
			}
			if c == '{' {
				s.state = stKeyOrClose
			} else {
				s.state = stValueOrClose
			}
		case '}', ']':
			if !s.canClose(c) {
				found = s.invalid()
				break scan
			}
			s.stack = s.stack[:len(s.stack)-1]
			if s.endValue() {
				found = true
				break scan
			}
		case 't', 'f', 'n':
			if !value {
				found = s.invalid()
				break scan
			}
			s.tok, s.lit = tokLiteral, literalRest(c)
		default:
			if !value || !isNumberStart(c) {
				found = s.invalid()
				break scan
			}
			s.tok, s.num = tokNumber, numNext(numStart, c)
		}
	}
	s.n = len(b)
	return found
}

// literalRest returns the rest of the literal that c, t, f or n, starts.
func literalRest(c byte) string {
	switch c {
	case 't':
		return "rue"
	case 'f':
		return "alse"
	}
	return "ull"
}

// canClose reports whether c, } or ], can close the object or array open.
func (s *valueScan) canClose(c byte) bool {
	open := byte('{')
	if c == ']' {
		open = '['
	}
	if len(s.stack) == 0 || s.stack[len(s.stack)-1] != open {
		return false
	}
	switch s.state {
	case stCommaOrClose:
		return true
	case stKeyOrClose:
		return c == '}'
	case stValueOrClose:
		return c == ']'
	}
	return false
}

// endValue ends the token or the object or array just read, which was a
// value, and reports whether that completes the top-level value.
func (s *valueScan) endValue() bool {
	s.tok = tokNone
	if len(s.stack) == 0 {
		s.state = stDone
		return true
	}
	s.state = stCommaOrClose
	return false
}

// invalid notes a byte that can't be valid where it is, and reports whether
// it's the first.
func (s *valueScan) invalid() bool {
	first := !s.bad
	s.bad = true
	return first
}

// The states of a number for valueScan: after the part of a number named.
const (
	numStart = iota // nothing yet
	numMinus        // a leading -
	numZero         // an integer part of 0
	numInt          // integer digits
	numDot          // the .
	numFrac         // fraction digits
	numE            // the e or E
	numESign        // the exponent's sign
	numExp          // exponent digits
	numEnded        // a byte that can't go on the number
)

// numNext returns the state of a number in state st after the byte c.
func numNext(st uint8, c byte) uint8 {
	digit := '0' <= c && c <= '9'
	switch st {
	case numStart:
		switch {
		case c == '-':
			return numMinus
		case c == '0':
			return numZero
		case digit:
			return numInt
		}
	case numMinus:
		switch {
		case c == '0':
			return numZero
		case digit:
			return numInt
		}
	case numZero, numInt, numFrac:
		switch {
		case digit && st != numZero:
			return st
		case c == '.' && st != numFrac:
			return numDot
		case c == 'e' || c == 'E':
			return numE
		}
	case numDot:
		if digit {
			return numFrac
		}
	case numE:
		switch {
		case c == '+' || c == '-':
			return numESign
		case digit:
			return numExp
		}
	case numESign, numExp:
		if digit {
			return numExp
		}
	}
	return numEnded
}

// spaceTable reports for each byte whether it's JSON whitespace.
var spaceTable = [256]bool{' ': true, '\t': true, '\n': true, '\r': true}

// strPlain reports for each byte whether, in a string and not after a
// backslash, it can't end the string, start an escape or be invalid.
var strPlain = func() (t [256]bool) {
	for c := 0x20; c < 256; c++ {
		t[c] = c != '"' && c != '\\'
	}
	return t
}()

// hasStringSpecial reports whether x, eight bytes of a string, has one that
// strPlain doesn't: a quote, a backslash or a control character.
func hasStringSpecial(x uint64) bool {
	return hasLess64(x, 0x20) ||
		hasLess64(x^(hasLessConstL64*'"'), 1) ||
		hasLess64(x^(hasLessConstL64*'\\'), 1)
}

// isHexDigit reports whether c is a hexadecimal digit.
func isHexDigit(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}

// DisallowUnknownFields is documented at https://golang.org/pkg/encoding/json/#Decoder.DisallowUnknownFields
func (dec *Decoder) DisallowUnknownFields() { dec.flags |= DisallowUnknownFields }

// UseNumber is documented at https://golang.org/pkg/encoding/json/#Decoder.UseNumber
func (dec *Decoder) UseNumber() { dec.flags |= UseNumber }

// DontCopyString is an extension to the standard encoding/json package
// which instructs the decoder to not copy strings loaded from the json
// payloads when possible. A string it doesn't copy is valid only until the
// next call to Decode, Token or More, which may reuse the memory it shares
// (see ZeroCopy).
func (dec *Decoder) DontCopyString() { dec.flags |= DontCopyString }

// DontCopyNumber is an extension to the standard encoding/json package
// which instructs the decoder to not copy numbers loaded from the json
// payloads when possible. A Number it doesn't copy is valid only until the
// next call to Decode, Token or More (see ZeroCopy).
func (dec *Decoder) DontCopyNumber() { dec.flags |= DontCopyNumber }

// DontCopyRawMessage is an extension to the standard encoding/json package
// which instructs the decoder to not allocate RawMessage values in separate
// memory buffers (see the documentation of the DontCopyRawMessage flag for
// more details). Such a value is valid only until the next call to Decode,
// Token or More (see ZeroCopy).
func (dec *Decoder) DontCopyRawMessage() { dec.flags |= DontCopyRawMessage }

// DontMatchCaseInsensitiveStructFields is an extension to the standard
// encoding/json package which instructs the decoder to not match object fields
// against struct fields in a case-insensitive way, the field names have to
// match exactly to be decoded into the struct field values.
func (dec *Decoder) DontMatchCaseInsensitiveStructFields() {
	dec.flags |= DontMatchCaseInsensitiveStructFields
}

// ZeroCopy is an extension to the standard encoding/json package which enables
// all the copy optimizations of the decoder.
//
// The strings, numbers and RawMessage values it decodes without copying
// share the memory of the Decoder's buffer, which its next call to Decode,
// Token or More may reuse for the input after them. So such a value is
// valid only until then, and a string may change after it, unlike any
// other Go string. Copy a value to keep it.
func (dec *Decoder) ZeroCopy() { dec.flags |= ZeroCopy }

// InputOffset returns the input stream byte offset just past the most
// recently decoded value or token, or 0 before the first, as in
// encoding/json. The whitespace after it is not counted, and an error
// reading the next value or token, including io.EOF, doesn't change the
// offset; but, as in encoding/json, after More, or Token returning io.EOF,
// it's the offset of the next token, if one has been read, and Token's
// io.EOF counts a comma or colon before it.
func (dec *Decoder) InputOffset() int64 {
	offset := dec.valueEnd
	switch {
	case !dec.hadPeeked && !dec.hadEOF:
	case dec.delim != 0:
		offset = dec.delimAt
		if dec.hadEOF {
			offset++
		}
	default:
		next := bytes.TrimLeft(dec.remain, " \n\r\t")
		if len(next) > 0 {
			offset += dec.dropped + int64(len(dec.remain)-len(next))
			if dec.hadEOF && (next[0] == ',' || next[0] == ':') {
				offset++
			}
		}
	}
	return offset
}

// Encoder is documented at https://golang.org/pkg/encoding/json/#Encoder
type Encoder struct {
	writer  io.Writer
	err     error
	flags   AppendFlags
	clrs    *Palette
	indentr *Indenter
}

// NewEncoder is documented at https://golang.org/pkg/encoding/json/#NewEncoder
func NewEncoder(w io.Writer) *Encoder { return &Encoder{writer: w, flags: EscapeHTML | SortMapKeys} }

// SetPalette sets the palette for the encoder to use. If c is nil, output isn't colored.
func (enc *Encoder) SetPalette(c *Palette) {
	enc.clrs = c
}

// Encode is documented at https://golang.org/pkg/encoding/json/#Encoder.Encode
func (enc *Encoder) Encode(v interface{}) error {
	if enc.err != nil {
		return enc.err
	}

	var err error
	buf := encoderBufferPool.Get().(*encoderBuffer) //nolint:errcheck

	// Note: unlike the original segmentio encoder, indentation is
	// performed via the Append function, whose body is appendTop.
	var punc *puncMarks
	if colorsPunc(enc.clrs) {
		punc = buf.punc.use(enc.clrs)
	}
	buf.data, err = appendTop(buf.data[:0], v, enc.flags, enc.clrs, punc, enc.indentr)
	if err != nil {
		encoderBufferPool.Put(buf)
		return err
	}

	buf.data = append(buf.data, '\n')
	b := buf.data

	// As in encoding/json, a write error is returned, and returned again by
	// every later call without encoding. An error from Append above isn't
	// kept, so a later call can still succeed.
	_, err = enc.writer.Write(b)
	encoderBufferPool.Put(buf)
	if err != nil {
		enc.err = err
	}
	return err
}

// SetEscapeHTML is documented at https://golang.org/pkg/encoding/json/#Encoder.SetEscapeHTML
func (enc *Encoder) SetEscapeHTML(on bool) {
	if on {
		enc.flags |= EscapeHTML
	} else {
		enc.flags &= ^EscapeHTML
	}
}

// SetIndent is documented at https://golang.org/pkg/encoding/json/#Encoder.SetIndent
func (enc *Encoder) SetIndent(prefix, indent string) {
	enc.indentr = NewIndenter(prefix, indent)
}

// SetSortMapKeys is an extension to the standard encoding/json package which
// allows the program to toggle sorting of map keys on and off.
func (enc *Encoder) SetSortMapKeys(on bool) {
	if on {
		enc.flags |= SortMapKeys
	} else {
		enc.flags &= ^SortMapKeys
	}
}

// SetTrustRawMessage skips value checking when encoding a raw json message. It should only
// be used if the values are known to be valid json, e.g. because they were originally created
// by json.Unmarshal. A trusted message that turns out not to be valid JSON is written without
// colors, but U+2028 and U+2029 are still escaped wherever they are, and with HTML escaping,
// <, > and & in what look like its strings.
func (enc *Encoder) SetTrustRawMessage(on bool) {
	if on {
		enc.flags |= TrustRawMessage
	} else {
		enc.flags &= ^TrustRawMessage
	}
}

var encoderBufferPool = sync.Pool{
	New: func() interface{} { return &encoderBuffer{data: make([]byte, 0, 4096)} },
}

// encoderBuffer is the reusable output buffer that Marshal and Encoder.Encode
// borrow from encoderBufferPool for the duration of one encode. Pooling a
// wrapper rather than the slice itself avoids an allocation on Put. It also
// keeps the colored punctuation marks of the encode before.
type encoderBuffer struct {
	data []byte
	punc puncMarks
}

// puncMarksPool has the punctuation marks for Append, which needs no buffer.
var puncMarksPool = sync.Pool{
	New: func() interface{} { return new(puncMarks) },
}
