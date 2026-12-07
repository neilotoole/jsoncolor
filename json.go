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
	TrustRawMessage
)

// ParseFlags is a type used to represent configuration options that can be
// applied when parsing json input.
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
	// value was found.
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
	ZeroCopy = DontCopyString | DontCopyNumber | DontCopyRawMessage
)

// Append acts like Marshal but appends the json representation to b instead of
// always reallocating a new slice.
//
// The indentr argument controls indentation. Pass nil for compact output, or
// construct an [Indenter] via [NewIndenter] to indent the output. The clrs
// argument may be nil to disable colorization.
func Append(b []byte, x interface{}, flags AppendFlags, clrs *Colors, indentr *Indenter) ([]byte, error) {
	if x == nil {
		return clrs.appendNull(b), nil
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
	b, err := c.encode(encoder{flags: flags, clrs: clrs, indentr: indentr}, b, p)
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
		err = finishError(err, start, indentr)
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
		return e.clrs.appendNull(b), nil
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

	if buf.data, err = Append(buf.data[:0], x, EscapeHTML|SortMapKeys, nil, indentr); err != nil {
		return nil, err
	}

	b := make([]byte, len(buf.data))
	copy(b, buf.data)
	encoderBufferPool.Put(buf)
	return b, nil
}

// Unmarshal is documented at https://golang.org/pkg/encoding/json/#Unmarshal
func Unmarshal(b []byte, x interface{}) error {
	r, err := Parse(b, x, 0)
	if len(r) == 0 {
		return err
	}
	// As in encoding/json (Go 1.27), a target that isn't a non-nil pointer
	// is reported before the input's syntax. An *InvalidUnmarshalError for
	// a valid target came from decoding, such as from an UnmarshalJSON
	// method, and a syntax error goes first, as for any other error.
	if _, ok := err.(*InvalidUnmarshalError); ok && !validTarget(x) { //nolint:errorlint // only Parse's own, never wrapped, matters
		return err
	}
	var e *SyntaxError
	if errors.As(err, &e) {
		return err
	}
	if err == nil {
		// The encoding/json package prioritizes reporting errors caused by
		// unexpected trailing bytes over other issues; here we emulate this
		// behavior by overriding the error.
		return syntaxError(r, "invalid character '%c' after top-level value", r[0])
	}
	// A decoder that failed partway, such as on a map key's UnmarshalText
	// error, leaves input that is not trailing. encoding/json reports a
	// syntax error anywhere in the input first, so its error stands only if
	// the input as a whole is valid.
	_, rest, perr := parseValue(skipSpaces(b))
	if perr != nil {
		return perr
	}
	if rest = skipSpaces(rest); len(rest) != 0 {
		return syntaxError(rest, "invalid character '%c' after top-level value", rest[0])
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

	r, err := c.decode(decoder{flags: flags}, skipSpaces(b), p)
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
	err    error
	flags  ParseFlags

	// valueEnd is the input offset just past the last value read, which
	// InputOffset reports. remain starts there, so that Buffered does too,
	// as in encoding/json: the whitespace after a value is skipped only
	// once the next value has been read. Unlike encoding/json, whitespace
	// that fills the buffer is dropped before it's refilled, so that a long
	// run of it doesn't grow the buffer; dropped counts it.
	valueEnd, dropped int64
}

// NewDecoder is documented at https://golang.org/pkg/encoding/json/#NewDecoder
func NewDecoder(r io.Reader) *Decoder { return &Decoder{reader: r} }

// Buffered is documented at https://golang.org/pkg/encoding/json/#Decoder.Buffered
func (dec *Decoder) Buffered() io.Reader {
	return bytes.NewReader(dec.remain)
}

// Decode is documented at https://golang.org/pkg/encoding/json/#Decoder.Decode
func (dec *Decoder) Decode(v interface{}) error {
	raw, err := dec.readValue()
	if err != nil {
		return err
	}
	_, err = Parse(raw, v, dec.flags)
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

// readValue reads one JSON value from the buffer and returns its raw bytes. It
// is optimized for the "one JSON value per line" case.
func (dec *Decoder) readValue() (v []byte, err error) {
	var n int
	var r []byte
	var spaces int
	var scan valueScan

	for {
		// remain starts with the whitespace before the value, which stays
		// in it until the value has been read (see valueEnd).
		var rest []byte
		rest, n = skipSpacesN(dec.remain[spaces:])
		n += spaces
		spaces = n
		if len(rest) != 0 && (dec.err != nil || scan.ready(rest)) {
			v, r, err = parseValue(rest)
			// A number that ends at the end of the buffer may go on in the
			// input not yet read, so it's taken only at the end of the
			// input. Any other value is complete when its last byte is.
			if err == nil && len(r) == 0 && dec.err == nil && isNumberStart(v[0]) {
				err = errNeedMore
			}
			if err == nil {
				dec.valueEnd += dec.dropped + int64(n+len(v))
				dec.dropped = 0
				dec.remain = r
				return v, nil
			}
			if len(r) != 0 {
				// Parsing of the next JSON value stopped at a position other
				// than the end of the input buffer, which indicaates that a
				// syntax error was encountered.
				return v, err
			}
		}

		if err = dec.err; err != nil {
			if len(rest) != 0 && errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			return v, err
		}

		// Keep small whitespace prefixes for Buffered even across short reads.
		if len(rest) == 0 && len(dec.remain) >= minBufferSize {
			dec.dropped += int64(len(dec.remain))
			dec.remain = nil
			spaces = 0
		}
		switch {
		case dec.buffer == nil:
			dec.buffer = make([]byte, 0, minBufferSize)
		case cap(dec.remain) == cap(dec.buffer):
			// remain already starts the buffer, as it does after the
			// first refill for a value: there's nothing to move.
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

		n, err = dec.reader.Read(dec.buffer[len(dec.buffer):cap(dec.buffer)])
		if n > 0 {
			dec.buffer = dec.buffer[:len(dec.buffer)+n]
			if err != nil {
				err = nil
			}
		} else if errors.Is(err, io.ErrUnexpectedEOF) {
			err = io.EOF
		}
		dec.remain = dec.buffer
		dec.err = err
	}
}

// valueScan follows a JSON value as a Decoder reads it, so that readValue
// parses the value only when that can tell it something: when the value may
// be complete, when its input has a byte that can't be valid there, or when
// its input has grown fourfold since the last parse. Parsing it again after
// every read instead would make reading a large value in small pieces
// quadratic. With growth of four rather than two, the parses before the
// last add up to at most 4/3 of the value's size rather than twice it, which
// pays for the scan.
//
// The cost is that a syntax error that valueScan doesn't see, such as a
// missing comma, is reported only once the input has grown fourfold or
// ended, rather than as soon as it's read.
type valueScan struct {
	n      int   // bytes of the value scanned
	parsed int   // bytes of the value when it was last parsed
	depth  int   // objects and arrays open
	str    bool  // in a string
	hex    int   // hex digits still to come in a \u escape
	num    uint8 // the state of a top-level number, for scanNumber
	esc    bool  // after a backslash in a string
	bad    bool  // seen a byte that can't be valid
}

// maxEagerNumber is how long a top-level number can be and still be parsed
// after every read, so that a syntax error in it, such as the e in 1.e, is
// reported as soon as it's read. Past that, it's parsed again only
// when a byte that can't be part of it arrives, or when it grows fourfold.
const maxEagerNumber = 64

// ready reports whether readValue should parse b, the value's input so far:
// the same bytes as at the last call, and any that a read has added since.
func (s *valueScan) ready(b []byte) bool {
	// The growth check goes first: it's true on the first call, so a
	// value already in the buffer, perhaps among many others, is parsed
	// without being scanned.
	var ready bool
	switch c := b[0]; {
	case len(b) >= 4*s.parsed:
		ready = true
	case c == '{' || c == '[' || c == '"':
		ready = s.scan(b)
	case isNumberStart(c):
		ready = len(b) <= maxEagerNumber || s.scanNumber(b)
	default:
		// A literal, or a syntax error: either is plain from its first
		// five bytes, and parsing it after every read stops there.
		ready = true
	}
	if ready {
		s.parsed = len(b)
	}
	return ready
}

// scanNumber scans b, a number, from where the last call stopped, following
// the grammar of a number. It reports whether b has a byte that can't go on
// the number where it is, which ends it, validly or not, as the - in 1-2
// does: that's reported only once.
func (s *valueScan) scanNumber(b []byte) bool {
	if s.num == numEnded {
		s.n = len(b)
		return false
	}
	for _, c := range b[s.n:] {
		if s.num = numNext(s.num, c); s.num == numEnded {
			s.n = len(b)
			return true
		}
	}
	s.n = len(b)
	return false
}

// The states of valueScan.scanNumber: after the part of a number named.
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

// scan scans b, an object, an array or a string, from where the last call
// stopped. It reports whether the value may now be complete, or has a byte
// that can't be valid where it is. Only the first such byte is reported: if
// parsing then asks for more input, as it might for some invalid input, the
// growth check keeps the parses bounded.
func (s *valueScan) scan(b []byte) bool {
	found := false
	i := s.n
	for i < len(b) {
		if s.str {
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
			}
			if i == len(b) {
				break
			}
			c := b[i]
			i++
			switch {
			case s.hex > 0:
				s.hex--
				if !isHexDigit(c) {
					s.hex = 0
					found = s.invalid() || found
				}
			case s.esc:
				s.esc = false
				switch c {
				case 'u':
					s.hex = 4
				case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
				default:
					found = s.invalid() || found
				}
			case c == '\\':
				s.esc = true
			case c == '"':
				s.str = false
				found = found || s.depth == 0
			default: // a control character
				found = s.invalid() || found
			}
			continue
		}

		for i < len(b) && scanPlain[b[i]] {
			i++
		}
		if i == len(b) {
			break
		}
		c := b[i]
		i++
		switch scanClass[c] {
		case scanQuote:
			s.str = true
		case scanOpen:
			s.depth++
		case scanClose:
			s.depth--
			found = found || s.depth <= 0
		case scanInvalid:
			found = s.invalid() || found
		}
	}
	s.n = len(b)
	return found
}

// The classes of bytes outside strings for valueScan.scan. scanNumByte is a
// byte of a number, and scanOther is whitespace, a comma or a colon, or a
// byte of a literal.
const (
	scanInvalid = iota
	scanOther
	scanNumByte
	scanQuote
	scanOpen
	scanClose
)

var scanClass = func() (t [256]uint8) {
	for _, c := range []byte(" \t\n\r,:aflnrstu") {
		t[c] = scanOther
	}
	for _, c := range []byte("-+.0123456789eE") {
		t[c] = scanNumByte
	}
	t['"'] = scanQuote
	t['{'], t['['] = scanOpen, scanOpen
	t['}'], t[']'] = scanClose, scanClose
	return t
}()

// scanPlain reports for each byte whether, outside strings, it's one that
// valueScan.scan passes over: of class scanOther or scanNumByte.
var scanPlain = func() (t [256]bool) {
	for c, class := range scanClass {
		t[c] = class == scanOther || class == scanNumByte
	}
	return t
}()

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

// invalid notes a byte that can't be valid, and reports whether it's the
// first.
func (s *valueScan) invalid() bool {
	first := !s.bad
	s.bad = true
	return first
}

// DisallowUnknownFields is documented at https://golang.org/pkg/encoding/json/#Decoder.DisallowUnknownFields
func (dec *Decoder) DisallowUnknownFields() { dec.flags |= DisallowUnknownFields }

// UseNumber is documented at https://golang.org/pkg/encoding/json/#Decoder.UseNumber
func (dec *Decoder) UseNumber() { dec.flags |= UseNumber }

// DontCopyString is an extension to the standard encoding/json package
// which instructs the decoder to not copy strings loaded from the json
// payloads when possible.
func (dec *Decoder) DontCopyString() { dec.flags |= DontCopyString }

// DontCopyNumber is an extension to the standard encoding/json package
// which instructs the decoder to not copy numbers loaded from the json
// payloads.
func (dec *Decoder) DontCopyNumber() { dec.flags |= DontCopyNumber }

// DontCopyRawMessage is an extension to the standard encoding/json package
// which instructs the decoder to not allocate RawMessage values in separate
// memory buffers (see the documentation of the DontcopyRawMessage flag for
// more detais).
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
func (dec *Decoder) ZeroCopy() { dec.flags |= ZeroCopy }

// InputOffset returns the input stream byte offset just past the most
// recently decoded value, or 0 before the first, as in encoding/json. The
// whitespace after the value is not counted, and an error reading the next
// value, including io.EOF, doesn't change the offset.
func (dec *Decoder) InputOffset() int64 {
	return dec.valueEnd
}

// Encoder is documented at https://golang.org/pkg/encoding/json/#Encoder
type Encoder struct {
	writer  io.Writer
	err     error
	flags   AppendFlags
	clrs    *Colors
	indentr *Indenter
}

// NewEncoder is documented at https://golang.org/pkg/encoding/json/#NewEncoder
func NewEncoder(w io.Writer) *Encoder { return &Encoder{writer: w, flags: EscapeHTML | SortMapKeys} }

// SetColors sets the colors for the encoder to use.
func (enc *Encoder) SetColors(c *Colors) {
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
	// performed via the Append function.
	buf.data, err = Append(buf.data[:0], v, enc.flags, enc.clrs, enc.indentr)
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
// by json.Unmarshal.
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
// wrapper rather than the slice itself avoids an allocation on Put.
type encoderBuffer struct{ data []byte }
