package jsoncolor

import (
	"bytes"
	"io"
	"reflect"
	"strconv"
	"unsafe"
)

// Tokenizer is an iterator-style type which can be used to progressively parse
// through a json input.
//
// Tokenizing json is useful to build highly efficient parsing operations, for
// example when doing tranformations on-the-fly where as the program reads the
// input and produces the transformed json to an output buffer.
//
// Here is a common pattern to use a tokenizer:
//
//	for t := json.NewTokenizer(b); t.Next(); {
//		switch t.Delim {
//		case '{':
//			...
//		case '}':
//			...
//		case '[':
//			...
//		case ']':
//			...
//		case ':':
//			...
//		case ',':
//			...
//		}
//
//		switch {
//		case t.Value.String():
//			...
//		case t.Value.Null():
//			...
//		case t.Value.True():
//			...
//		case t.Value.False():
//			...
//		case t.Value.Number():
//			...
//		}
//	}
type Tokenizer struct {
	// When the tokenizer is positioned on a json delimiter this field is not
	// zero. In this case the possible values are '{', '}', '[', ']', ':', and
	// ','.
	Delim Delim

	// This field contains the raw json token that the tokenizer is pointing at.
	// When Delim is not zero, this field is a single-element byte slice
	// containing the delimiter value. Otherwise, this field holds values like
	// null, true, false, numbers, or quoted strings. It points into the
	// tokenizer's input, whose bytes it shares. Its capacity is its length,
	// so that appending to it at its full length allocates, and doesn't
	// write over the tokens after it.
	Value RawValue

	// When the tokenizer has encountered invalid content this field is not nil.
	Err error

	// When the value is in an array or an object, this field contains the depth
	// at which it was found.
	Depth int

	// When the value is in an array or an object, this field contains the
	// position at which it was found.
	Index int

	// This field is true when the value is the key of an object.
	IsKey bool

	// Tells whether the next value read from the tokenizer is a key.
	isKey bool

	// json input for the tokenizer, pointing at data right after the last token
	// that was parsed.
	json []byte

	// Stack used to track entering and leaving arrays, objects, and keys. The
	// buffer is used as a AppendPre-allocated space to
	stack  []state
	buffer [8]state
}

// state is one entry of the Tokenizer's container stack: the kind of
// container being tokenized and the number of values seen in it so far,
// which is what drives Tokenizer.Index and, for objects, the alternation
// between keys and values.
type state struct {
	typ scope
	len int
}

// scope identifies the kind of container a Tokenizer is inside: an array or
// an object.
type scope int

const (
	inArray scope = iota
	inObject
)

// NewTokenizer constructs a new Tokenizer which reads its json input from b.
func NewTokenizer(b []byte) *Tokenizer { return &Tokenizer{json: b} }

// Reset erases the state of t and re-initializes it with the json input from b.
func (t *Tokenizer) Reset(b []byte) {
	// This code is similar to:
	//
	//	*t = Tokenizer{json: b}
	//
	// However, it does not compile down to an invocation of duff-copy, which
	// ends up being slower and prevents the code from being inlined.
	t.Delim = 0
	t.Value = nil
	t.Err = nil
	t.Depth = 0
	t.Index = 0
	t.IsKey = false
	t.isKey = false
	t.json = b
	t.stack = nil
}

// Next returns a new tokenizer pointing at the next token, or the zero-value of
// Tokenizer if the end of the json input has been reached.
//
// If the tokenizer encounters malformed json while reading the input the method
// sets t.Err to an error describing the issue, and returns false. Once an error
// has been encountered, the tokenizer will always fail until its input is
// cleared by a call to its Reset method.
func (t *Tokenizer) Next() bool {
	if t.Err != nil {
		return false
	}

	// Inlined code of the skipSpaces function, this give a ~15% speed boost.
	i := 0
skipLoop:
	for _, c := range t.json {
		switch c {
		case sp, ht, nl, cr:
			i++
		default:
			break skipLoop
		}
	}

	if t.json = t.json[i:]; len(t.json) == 0 {
		t.Reset(nil)
		return false
	}

	var d Delim
	var v []byte
	var b []byte
	var err error

	switch t.json[0] {
	case '"':
		v, b, err = parseString(t.json)
	case 'n':
		v, b, err = parseNull(t.json)
	case 't':
		v, b, err = parseTrue(t.json)
	case 'f':
		v, b, err = parseFalse(t.json)
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		v, b, err = parseNumber(t.json)
	case '{', '}', '[', ']', ':', ',':
		d, v, b = Delim(t.json[0]), t.json[:1], t.json[1:]
	default:
		v, b, err = t.json[:1], t.json[1:], syntaxError(t.json, "expected token but found '%c'", t.json[0])
	}

	t.Delim = d
	// Capped, so that appending to it doesn't write over the tokens after
	// it, which Next reads (#157).
	t.Value = RawValue(v[:len(v):len(v)])
	t.Err = err
	t.Depth = t.depth()
	t.Index = t.index()
	t.IsKey = d == 0 && t.isKey
	t.json = b

	if d != 0 {
		switch d {
		case '{':
			t.isKey = true
			t.push(inObject)
		case '[':
			t.push(inArray)
		case '}':
			t.isKey = false // Still true if the object is empty.
			err = t.pop(inObject)
			t.Depth--
			t.Index = t.index()
		case ']':
			err = t.pop(inArray)
			t.Depth--
			t.Index = t.index()
		case ':':
			t.isKey = false
		case ',':
			if len(t.stack) == 0 {
				err = syntaxError(t.json, "found unexpected character while tokenizing json input")
				break
			}
			if t.is(inObject) {
				t.isKey = true
			}
			t.stack[len(t.stack)-1].len++
		}
		t.Err = err
	}

	return (d != 0 || len(v) != 0) && err == nil
}

func (t *Tokenizer) push(typ scope) {
	if t.stack == nil {
		t.stack = t.buffer[:0]
	}
	t.stack = append(t.stack, state{typ: typ, len: 1})
}

func (t *Tokenizer) pop(expect scope) error {
	i := len(t.stack) - 1

	if i < 0 {
		return syntaxError(t.json, "found unexpected character while tokenizing json input")
	}

	if found := t.stack[i]; expect != found.typ {
		return syntaxError(t.json, "found unexpected character while tokenizing json input")
	}

	t.stack = t.stack[:i]
	return nil
}

func (t *Tokenizer) is(typ scope) bool {
	return len(t.stack) != 0 && t.stack[len(t.stack)-1].typ == typ
}

func (t *Tokenizer) depth() int {
	return len(t.stack)
}

func (t *Tokenizer) index() int {
	if len(t.stack) == 0 {
		return 0
	}
	return t.stack[len(t.stack)-1].len - 1
}

// RawValue represents a raw json value, it is intended to carry null, true,
// false, number, and string values only.
type RawValue []byte

// String returns true if v contains a string value.
func (v RawValue) String() bool { return len(v) != 0 && v[0] == '"' }

// Null returns true if v contains a null value.
func (v RawValue) Null() bool { return len(v) != 0 && v[0] == 'n' }

// True returns true if v contains a true value.
func (v RawValue) True() bool { return len(v) != 0 && v[0] == 't' }

// False returns true if v contains a false value.
func (v RawValue) False() bool { return len(v) != 0 && v[0] == 'f' }

// Number returns true if v contains a number value.
func (v RawValue) Number() bool {
	if len(v) != 0 {
		switch v[0] {
		case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
			return true
		}
	}
	return false
}

// AppendUnquote writes the unquoted version of the string value in v into b.
func (v RawValue) AppendUnquote(b []byte) []byte {
	s, r, isNew, err := parseStringUnquote([]byte(v), b)
	if err != nil {
		panic(err)
	}
	if len(r) != 0 {
		panic(syntaxError(r, "unexpected trailing tokens after json value"))
	}
	if isNew {
		b = s
	} else {
		b = append(b, s...)
	}
	return b
}

// Unquote returns the unquoted version of the string value in v.
func (v RawValue) Unquote() []byte {
	return v.AppendUnquote(nil)
}

// What follows is the Decoder's Token and More, and the state that they and
// Decode share, which follows encoding/json/jsontext's Decoder, on which
// encoding/json's is built in Go 1.27: its ReadToken, ReadValue and
// PeekKind, its state machine, and its errors as encoding/json reports them
// (see transformSyntacticError there).

// Where an invalid character is, in jsontext's terms (see invalidChar).
const (
	whereValueStart  = "at start of value"
	whereAfterMember = "after object value (expecting ',' or '}')"
	whereAfterElem   = "after array element (expecting ',' or ']')"
)

// tokenState is an object or array that Token has read into: whether it's
// an object, and the names and values, or the elements, read in it so far.
type tokenState struct {
	object bool
	n      int64
}

// streamEndError is the end of the input partway through a value, or
// within an object or array that Token has read into, at offset: Decode
// returns io.ErrUnexpectedEOF for it, Token io.EOF or io.ErrUnexpectedEOF,
// and More a *SyntaxError, as encoding/json does.
type streamEndError struct{ offset int64 }

func (e *streamEndError) Error() string { return errUnexpectedEnd }

// errUnexpectedEnd is encoding/json's message for the end of the input
// partway through a value.
const errUnexpectedEnd = "unexpected end of JSON input"

// last returns the innermost object or array that Token has read into, or
// nil at the top level.
func (dec *Decoder) last() *tokenState {
	if len(dec.tokens) == 0 {
		return nil
	}
	return &dec.tokens[len(dec.tokens)-1]
}

// needName reports whether the next token must be an object's name.
func (dec *Decoder) needName() bool {
	t := dec.last()
	return t != nil && t.object && t.n%2 == 0
}

// needDelim returns the comma or colon that must come before a token of
// kind next (see tokenKind), or 0 if neither may.
func (dec *Decoder) needDelim(next byte) byte {
	t := dec.last()
	switch {
	case t == nil:
		return 0
	case t.object && t.n%2 == 1:
		return ':'
	case t.n > 0 && next != '}' && next != ']':
		return ','
	}
	return 0
}

// tokenKind returns the kind of token that c starts: c itself, '0' for a
// number, or 0 if no token starts with c.
func tokenKind(c byte) byte {
	switch c {
	case 'n', 'f', 't', '"', '{', '}', '[', ']':
		return c
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return '0'
	}
	return 0
}

// invalidChar returns the *SyntaxError for the character at remain[i],
// invalid where it is.
func (dec *Decoder) invalidChar(i int, where string) error {
	return invalidCharAt(dec.remain, i, where).decodeSyntaxError(dec.offsetAt(0))
}

// structuralError returns the *SyntaxError msg for the token at remain[i].
func (dec *Decoder) structuralError(i int, msg string) error {
	return newSyntaxError(syntaxErrorReplacer.Replace(msg), dec.offsetAt(i)+1)
}

// mismatchError returns the *SyntaxError for the } or ] at remain[i], which
// can't close the object or array, or the top level, that it's in.
func (dec *Decoder) mismatchError(i int) error {
	return dec.invalidChar(i, dec.mismatchWhere())
}

// mismatchWhere returns where a } or ] that can't close the innermost
// object or array that Token has read into is reported to be, as jsontext
// reports it: after its last name and value, or element.
func (dec *Decoder) mismatchWhere() string {
	if t := dec.last(); t != nil && t.n > 0 {
		if t.object {
			return whereAfterMember
		}
		return whereAfterElem
	}
	return whereValueStart
}

// valueError returns the first error in the JSON value at the start of b,
// after any whitespace, within depth objects and arrays, or nil. As in
// jsontext, a } or ] where a value must be, anywhere in the value, is
// reported against the innermost object or array that Token has read into,
// if it can't close that (see mismatchWhere): jsontext checks it against
// the tokens read, not the value being read.
func (dec *Decoder) valueError(b []byte, depth int) *scanError {
	_, serr := scanSyntax(b, skipJSONSpace(b, 0), depth+1, maxDepth)
	if serr != nil && serr.label == labelCharacter && serr.where == whereValueStart {
		if t := dec.last(); t != nil && (serr.what == "]" && t.object || serr.what == "}" && !t.object) {
			serr.where = dec.mismatchWhere()
		}
	}
	return serr
}

// next returns the offset in remain of the next token, past any whitespace
// and the comma or colon before it, which are checked, and the token's
// kind (see tokenKind), reading more input as needed.
func (dec *Decoder) next() (i int, kind byte, err error) {
	i, ok := dec.skipSpace(0, nil)
	// A comma or colon already read past, with the whitespace after it
	// that filled the buffer, is no longer in remain (see delim).
	delim, first := dec.delim, i
	if ok && delim == 0 {
		if c := dec.remain[i]; c == ',' || c == ':' {
			delim = c
			i, ok = dec.skipSpace(i+1, &first)
		}
	}
	if !ok {
		switch {
		case delim != 0 && dec.needDelim('"') != delim:
			// The comma or colon is checked first, as if a string came
			// next, which always may.
			return i, 0, dec.delimError(first, '"')
		case dec.rerr != io.EOF: //nolint:errorlint // only io.EOF itself ends the input
			return i, 0, dec.rerr
		case delim == 0 && dec.last() == nil:
			return i, 0, io.EOF
		}
		return i, 0, &streamEndError{offset: dec.offsetAt(i)}
	}
	kind = tokenKind(dec.remain[i])
	if dec.needDelim(kind) != delim {
		return i, 0, dec.delimError(first, kind)
	}
	return i, kind, nil
}

// delimError returns the *SyntaxError for the comma or colon before the
// next token, at remain[i] or dropped from it (see delim), or for the token
// at remain[i] if there's neither, which can't come before a token of kind
// next.
func (dec *Decoder) delimError(i int, next byte) error {
	where := whereValueStart
	switch dec.needDelim(next) {
	case ':':
		where = "after object name (expecting ':')"
	case ',':
		if dec.last().object {
			where = whereAfterMember
		} else {
			where = whereAfterElem
		}
	}
	if dec.delim != 0 {
		e := scanError{label: labelCharacter, what: string(dec.delim), where: where}
		return e.decodeSyntaxError(dec.delimAt)
	}
	return dec.invalidChar(i, where)
}

// readNextValue reads the next JSON value for Decode, after any comma or
// colon before it.
func (dec *Decoder) readNextValue() ([]byte, error) {
	// At the top level, a value already in the buffer, with only
	// whitespace before it, needs none of next's checks: it's the common
	// case, of a stream of values, so it's taken first.
	i := 0
	for i < len(dec.remain) && spaceTable[dec.remain[i]] {
		i++
	}
	if len(dec.tokens) == 0 && dec.delim == 0 && i < len(dec.remain) && dec.remain[i] != ',' && dec.remain[i] != ':' {
		v, end, err := dec.readValue(i, 0)
		if err != nil {
			return nil, err
		}
		dec.advance(end)
		return v, nil
	}

	i, kind, err := dec.next()
	if err != nil {
		return nil, err
	}
	v, end, err := dec.readValue(i, len(dec.tokens))
	if err != nil {
		return nil, err
	}
	if kind != '"' && dec.needName() {
		return nil, dec.structuralError(i, "object member name must be a string")
	}
	dec.advance(end)
	if t := dec.last(); t != nil {
		t.n++
	}
	return v, nil
}

// Token is documented at https://golang.org/pkg/encoding/json/#Decoder.Token
func (dec *Decoder) Token() (Token, error) {
	if dec.err != nil {
		return nil, dec.err
	}
	dec.rerr = nil
	tok, num, err := dec.readToken()
	if err != nil {
		if _, ok := err.(*streamEndError); ok { //nolint:errorlint // internal type, never wrapped
			// As in encoding/json, which reports only io.EOF if the input
			// ends with whole tokens, even within an object or array, and
			// io.ErrUnexpectedEOF if within one.
			if len(bytes.Trim(dec.remain, " \r\n\t,:")) == 0 {
				dec.hadEOF = true
				return nil, io.EOF
			}
			return nil, io.ErrUnexpectedEOF
		}
		return nil, err
	}
	dec.hadPeeked, dec.hadEOF = false, false
	if num != nil {
		return dec.numberToken(num)
	}
	return tok, nil
}

// numberToken returns the number raw as Token does: as a Number if
// UseNumber is set, and otherwise as a float64.
func (dec *Decoder) numberToken(raw []byte) (Token, error) {
	if dec.flags&UseNumber != 0 {
		return Number(raw), nil
	}
	f, err := strconv.ParseFloat(string(raw), 64)
	if err != nil {
		return nil, &UnmarshalTypeError{Value: "number " + string(raw), Type: reflect.TypeOf(f), Offset: dec.InputOffset()}
	}
	return f, nil
}

// readToken reads the next token, returning a number as its bytes, num, for
// Token to convert after the token has been read. (Returned as a Token, the
// bytes would be boxed, an allocation for every number.)
func (dec *Decoder) readToken() (tok Token, num []byte, err error) {
	i, kind, err := dec.next()
	if err != nil {
		return nil, nil, err
	}
	t := dec.last()
	switch kind {
	case '{', '[':
		switch {
		case dec.needName():
			return nil, nil, dec.structuralError(i, "object member name must be a string")
		case len(dec.tokens) == maxDepth:
			return nil, nil, dec.structuralError(i, maxDepthMessage)
		}
		if t != nil {
			t.n++
		}
		dec.tokens = append(dec.tokens, tokenState{object: kind == '{'})
		dec.advance(i + 1)
		return Delim(kind), nil, nil
	case '}', ']':
		switch {
		case t == nil || t.object != (kind == '}'):
			return nil, nil, dec.mismatchError(i)
		case t.object && t.n%2 == 1:
			return nil, nil, dec.structuralError(i, "missing value after object name")
		}
		dec.tokens = dec.tokens[:len(dec.tokens)-1]
		dec.advance(i + 1)
		return Delim(kind), nil, nil
	case 0:
		return nil, nil, dec.invalidChar(i, whereValueStart)
	}

	v, end, err := dec.readValue(i, len(dec.tokens))
	if err != nil {
		return nil, nil, err
	}
	if kind != '"' && dec.needName() {
		return nil, nil, dec.structuralError(i, "object member name must be a string")
	}
	dec.advance(end)
	if t != nil {
		t.n++
	}
	switch kind {
	case 'n':
		return nil, nil, nil // a JSON null is a nil Token, as in encoding/json
	case 't':
		return true, nil, nil
	case 'f':
		return false, nil, nil
	case '0':
		return nil, v, nil
	}
	// Unquoted as decodeString does, but into a string that doesn't escape,
	// as it would through parse, an allocation for every string.
	b, _, isNew, err := parseStringUnquote(v, nil)
	if err != nil {
		return nil, nil, err
	}
	if isNew && cap(b) <= 2*len(b) {
		// b is a new slice, which the string can share, saving a copy. Its
		// capacity is the length of the quoted input, so a string written
		// mostly as escapes, such as \u0041, is copied instead, so that
		// it doesn't keep up to six times its length alive.
		return unsafe.String(unsafe.SliceData(b), len(b)), nil, nil
	}
	return string(b), nil, nil
}

// More is documented at https://golang.org/pkg/encoding/json/#Decoder.More
func (dec *Decoder) More() bool {
	dec.hadPeeked = true
	dec.rerr = nil
	i, kind, err := dec.next()
	if err == nil && kind != 0 {
		return kind != ']' && kind != '}'
	}
	if dec.err == nil {
		// As in encoding/json, the error is returned by every later call.
		switch e := err.(type) { //nolint:errorlint // internal type, never wrapped
		case nil:
			err = dec.invalidChar(i, whereValueStart)
		case *streamEndError:
			err = newSyntaxError(errUnexpectedEnd, e.offset)
		}
		dec.err = err
	}
	return dec.err != io.EOF //nolint:errorlint // only io.EOF itself
}

// endsInNumber reports whether b, the input of a value so far, ends in a
// number that may end there.
func (s *valueScan) endsInNumber(b []byte) bool {
	s.scan(b)
	if s.bad || s.tok != tokNumber {
		return false
	}
	switch s.num {
	case numZero, numInt, numFrac, numExp:
		return true
	}
	return false
}

// endNumber ends the number being read, within an object or array.
func (s *valueScan) endNumber() { s.endValue() }

// endedNumberError returns the *SyntaxError for b[i], which follows a
// number that an io.EOF ended within the innermost object or array in
// stack, '{' or '[', as encoding/json reports it, base bytes into the
// stream: a byte that would have gone on the number can't follow it.
func endedNumberError(b []byte, i int, stack []byte, base int64) error {
	where := whereAfterElem
	if stack[len(stack)-1] == '{' {
		where = whereAfterMember
	}
	return invalidCharAt(b, i, where).decodeSyntaxError(base)
}
