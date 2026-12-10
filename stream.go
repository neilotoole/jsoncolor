package jsoncolor

import (
	"bytes"
	"io"
	"reflect"
	"strconv"
	"unsafe"
)

// This file has the Decoder's Token and More, and the state that they and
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
