// Portions of this file are adapted from Go's encoding/json (v2_scanner.go),
// encoding/json/jsontext (encode.go, errors.go) and
// encoding/json/internal/jsonwire (decode.go, wire.go):
//
// Copyright 2010, 2020, 2023 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE-GO file.

package jsoncolor

import (
	"reflect"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
	"unsafe"
)

// compactError returns the error that Go 1.27's encoding/json, as built by
// default (backed by json/v2), returns from Compact for src: nil if src is
// one valid JSON value with optional surrounding whitespace, and otherwise
// a *SyntaxError with its message and offset. The encoder reports invalid
// MarshalJSON output and RawMessage values with it.
//
// It is computed here rather than by calling Compact, because with
// GOEXPERIMENT=nojsonv2 Compact is the older implementation, whose messages
// and offsets differ, and jsoncolor keeps the default behavior in that mode
// too (#98). It follows encoding/json/jsontext's AppendFormat with the
// options Compact passes (legacy error semantics, duplicate names and
// invalid UTF-8 allowed), then encoding/json's transformSyntacticError.
func compactError(src []byte) error {
	if serr := scanJSON(src, maxDepth); serr != nil {
		return serr.syntaxError()
	}
	return nil
}

// scanJSON returns the first error in src as compactError reports it, or
// nil, where nesting more than limit objects and arrays is an error too.
func scanJSON(src []byte, limit int) *scanError {
	n := skipJSONSpace(src, 0)
	n, serr := scanSyntax(src, n, 1, limit)
	if serr == nil {
		n = skipJSONSpace(src, n)
		if n < len(src) {
			serr = invalidCharAt(src, n, "after top-level value")
		}
	}
	return serr
}

// scanError is an error found at offset pos in the input to compactError:
// the end of input, the maximum depth, or invalid text (what, with label
// and where as in jsonwire.InvalidTextError).
type scanError struct {
	pos                int
	eof, depth         bool
	label, what, where string

	// number reports that the input ended in a number, which starts at
	// numberStart: decoding reports that offset (see decodeSyntaxError).
	number      bool
	numberStart int
}

func scanEOF(pos int) *scanError { return &scanError{pos: pos, eof: true} }

// numberEOF reports the end of input at pos, in the number at start.
func numberEOF(pos, start int) *scanError {
	return &scanError{pos: pos, eof: true, number: true, numberStart: start}
}

// invalidCharAt reports the character at s[pos] as invalid, where it was.
func invalidCharAt(s []byte, pos int, where string) *scanError {
	_, n := utf8.DecodeRune(s[pos:])
	return &scanError{pos: pos, label: "character", what: string(s[pos : pos+n]), where: where}
}

// syntaxErrorReplacer is encoding/json's, which rewords jsontext's errors
// in the older implementation's terms.
var syntaxErrorReplacer = strings.NewReplacer(
	"object name", "object key",
	"at start of value", "looking for beginning of value",
	"at start of string", "looking for beginning of object key string",
	"after object value", "after object key:value pair",
	"in number", "in numeric literal",
)

// syntaxError returns e as encoding/json reports it. As with legacy error
// semantics in jsontext, the offset of invalid text is after it, and of a
// structural error one past where it was found.
func (e *scanError) syntaxError() *SyntaxError {
	switch {
	case e.eof:
		return newSyntaxError(e.message(), int64(e.pos))
	case e.depth:
		return newSyntaxError(e.message(), int64(e.pos)+1)
	}
	return newSyntaxError(e.message(), int64(e.pos+len(e.what)))
}

// decodeSyntaxError returns e as encoding/json reports it from decoding,
// base bytes into the stream: as from Compact (see syntaxError), but for
// two things, as Go 1.27 does. Invalid text after an array's element is
// "after array element", not "after array value", and the end of the input
// in a number, such as "1e", is at the number, not where it ends.
func (e *scanError) decodeSyntaxError(base int64) *SyntaxError {
	se := e.syntaxError()
	if !e.eof && !e.depth {
		if msg := decodeSyntaxErrorReplacer.Replace(e.message()); msg != e.message() {
			se = newSyntaxError(msg, se.Offset)
		}
	}
	if e.number {
		se.Offset = int64(e.numberStart)
	}
	se.Offset += base
	return se
}

// decodeSyntaxErrorReplacer rewords a syntax error from Compact's terms to
// decoding's (see decodeSyntaxError).
var decodeSyntaxErrorReplacer = strings.NewReplacer("after array value", "after array element")

// unmarshalSyntaxError returns the *SyntaxError that encoding/json's
// Unmarshal returns for src, which it checks as a whole before decoding,
// trailing input included, or nil if src is one valid JSON value.
func unmarshalSyntaxError(src []byte) error {
	if serr := scanJSON(src, maxDepth); serr != nil {
		return serr.decodeSyntaxError(0)
	}
	return nil
}

// valueSyntaxError returns the *SyntaxError for the JSON value at the start
// of src, after any whitespace, as encoding/json reports it from decoding,
// base bytes into the stream, or nil if the value is valid. What follows
// the value isn't checked.
func valueSyntaxError(src []byte, base int64) error {
	if serr := valueScanError(src); serr != nil {
		return serr.decodeSyntaxError(base)
	}
	return nil
}

// valueScanError returns the first error in the JSON value at the start of
// src, after any whitespace, or nil (see valueSyntaxError).
func valueScanError(src []byte) *scanError {
	_, serr := scanSyntax(src, skipJSONSpace(src, 0), 1, maxDepth)
	return serr
}

// message is e's message as encoding/json reports it.
func (e *scanError) message() string {
	switch {
	case e.eof:
		return "unexpected end of JSON input"
	case e.depth:
		return maxDepthMessage
	}
	msg := invalidTextMessage(e.label, e.what, e.where)
	if i := strings.Index(msg, " (expecting"); i >= 0 && !strings.Contains(msg, " in literal") {
		msg = msg[:i]
	}
	return syntaxErrorReplacer.Replace(msg)
}

// invalidTextMessage is jsonwire.InvalidTextError's message.
func invalidTextMessage(label, what, where string) string {
	var w string
	needEscape := strings.ContainsFunc(what, func(r rune) bool {
		return r == '`' || r == utf8.RuneError || unicode.IsSpace(r) || !unicode.IsPrint(r)
	})
	switch {
	case utf8.RuneCountInString(what) == 1:
		if r, n := utf8.DecodeRuneInString(what); r == utf8.RuneError && n == 1 {
			w = `'\x` + strconv.FormatUint(uint64(what[0]), 16) + `'`
		} else {
			w = strconv.QuoteRune(r)
		}
	case needEscape:
		w = strconv.Quote(what)
	default:
		w = "`" + what + "`"
	}
	return strings.TrimSuffix("invalid "+label+" "+w+" "+where, " ")
}

// newSyntaxError returns a *SyntaxError with message msg and offset
// offset. SyntaxError's message is unexported, with no constructor, so it
// is set by name through reflect, as for MarshalerError; should a future Go
// release rename it, the error still carries the offset.
func newSyntaxError(msg string, offset int64) *SyntaxError {
	se := &SyntaxError{Offset: offset}
	f := reflect.ValueOf(se).Elem().FieldByName("msg")
	if f.IsValid() && f.Kind() == reflect.String {
		reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().SetString(msg)
	}
	return se
}

func skipJSONSpace(s []byte, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\r' || s[i] == '\n') {
		i++
	}
	return i
}

// scanSyntax scans the JSON value at s[i:], at the given depth (1 at the
// top level), and returns the offset after it.
func scanSyntax(s []byte, i, depth, limit int) (int, *scanError) {
	if i >= len(s) {
		return i, scanEOF(i)
	}
	switch c := s[i]; {
	case c == 'n':
		return scanLiteral(s, i, "null")
	case c == 'f':
		return scanLiteral(s, i, "false")
	case c == 't':
		return scanLiteral(s, i, "true")
	case c == '"':
		return scanString(s, i)
	case c == '-' || '0' <= c && c <= '9':
		return scanNumber(s, i)
	case c == '{':
		return scanObject(s, i, depth, limit)
	case c == '[':
		return scanArray(s, i, depth, limit)
	default:
		return i, invalidCharAt(s, i, "at start of value")
	}
}

func scanLiteral(s []byte, i int, lit string) (int, *scanError) {
	for k := 0; i+k < len(s) && k < len(lit); k++ {
		if s[i+k] != lit[k] {
			return i, invalidCharAt(s, i+k,
				"in literal "+lit+" (expecting "+strconv.QuoteRune(rune(lit[k]))+")")
		}
	}
	if len(s)-i < len(lit) {
		return i, scanEOF(len(s))
	}
	return i + len(lit), nil
}

// scanString scans a JSON string, in which invalid UTF-8 is allowed, as is
// an unpaired surrogate escape.
func scanString(s []byte, i int) (int, *scanError) {
	if s[i] != '"' {
		return i, invalidCharAt(s, i, `at start of string (expecting '"')`)
	}
	n := i + 1
	for n < len(s) {
		for n < len(s) && s[n] < utf8.RuneSelf && s[n] >= ' ' && s[n] != '\\' && s[n] != '"' {
			n++
		}
		if n >= len(s) {
			break
		}
		if s[n] == '"' {
			return n + 1, nil
		}
		switch r, rn := utf8.DecodeRune(s[n:]); {
		case rn > 1:
			n += rn
		case r == '\\':
			if len(s) < n+2 {
				return i, scanEOF(n)
			}
			switch s[n+1] {
			case '/', '"', '\\', 'b', 'f', 'n', 'r', 't':
				n += 2
			case 'u':
				if len(s) < n+6 {
					if isHexPrefix(s[n+2:]) {
						return i, scanEOF(n)
					}
					return i, invalidEscape(n, s[n:])
				}
				if !isHexPrefix(s[n+2 : n+6]) {
					return i, invalidEscape(n, s[n:n+6])
				}
				n += 6
			default:
				return i, invalidEscape(n, s[n:n+2])
			}
		case r == utf8.RuneError:
			if !utf8.FullRune(s[n:]) {
				return i, scanEOF(n)
			}
			n++
		default: // r < ' '
			return i, invalidCharAt(s, n, "in string (expecting non-control character)")
		}
	}
	return i, scanEOF(len(s))
}

func invalidEscape(pos int, what []byte) *scanError {
	return &scanError{pos: pos, label: "escape sequence", what: string(what), where: "in string"}
}

// isHexPrefix reports whether b holds only hex digits.
func isHexPrefix(b []byte) bool {
	for _, c := range b {
		switch {
		case '0' <= c && c <= '9', 'a' <= c && c <= 'f', 'A' <= c && c <= 'F':
		default:
			return false
		}
	}
	return true
}

func scanNumber(s []byte, i int) (int, *scanError) {
	const where = "in number (expecting digit)"
	digits := func(n int) int {
		for n < len(s) && '0' <= s[n] && s[n] <= '9' {
			n++
		}
		return n
	}
	n := i
	if s[n] == '-' {
		n++
	}
	switch {
	case n >= len(s):
		return i, scanEOF(i)
	case s[n] == '0':
		n++
	case '1' <= s[n] && s[n] <= '9':
		n = digits(n + 1)
	default:
		return i, invalidCharAt(s, n, where)
	}
	if n < len(s) && s[n] == '.' {
		dot := n
		n++
		switch {
		case n >= len(s):
			return i, numberEOF(dot, i)
		case '0' <= s[n] && s[n] <= '9':
			n = digits(n + 1)
		default:
			return i, invalidCharAt(s, n, where)
		}
	}
	if n < len(s) && (s[n] == 'e' || s[n] == 'E') {
		exp := n
		n++
		if n < len(s) && (s[n] == '-' || s[n] == '+') {
			n++
		}
		switch {
		case n >= len(s):
			return i, numberEOF(exp, i)
		case '0' <= s[n] && s[n] <= '9':
			n = digits(n + 1)
		default:
			return i, invalidCharAt(s, n, where)
		}
	}
	return n, nil
}

func scanObject(s []byte, i, depth, limit int) (int, *scanError) {
	if depth > limit {
		return i, &scanError{pos: i, depth: true}
	}
	n := skipJSONSpace(s, i+1)
	if n >= len(s) {
		return i, scanEOF(n)
	}
	if s[n] == '}' {
		return n + 1, nil
	}
	for {
		if n = skipJSONSpace(s, n); n >= len(s) {
			return i, scanEOF(n)
		}
		m, serr := scanString(s, n)
		if serr != nil {
			return i, serr
		}
		if n = skipJSONSpace(s, m); n >= len(s) {
			return i, scanEOF(n)
		}
		if s[n] != ':' {
			return i, invalidCharAt(s, n, "after object name (expecting ':')")
		}
		if n = skipJSONSpace(s, n+1); n >= len(s) {
			return i, scanEOF(n)
		}
		if m, serr = scanSyntax(s, n, depth+1, limit); serr != nil {
			return i, serr
		}
		if n = skipJSONSpace(s, m); n >= len(s) {
			return i, scanEOF(n)
		}
		switch s[n] {
		case ',':
			n++
		case '}':
			return n + 1, nil
		default:
			return i, invalidCharAt(s, n, "after object value (expecting ',' or '}')")
		}
	}
}

func scanArray(s []byte, i, depth, limit int) (int, *scanError) {
	if depth > limit {
		return i, &scanError{pos: i, depth: true}
	}
	n := skipJSONSpace(s, i+1)
	if n >= len(s) {
		return i, scanEOF(n)
	}
	if s[n] == ']' {
		return n + 1, nil
	}
	for {
		if n = skipJSONSpace(s, n); n >= len(s) {
			return i, scanEOF(n)
		}
		m, serr := scanSyntax(s, n, depth+1, limit)
		if serr != nil {
			return i, serr
		}
		if n = skipJSONSpace(s, m); n >= len(s) {
			return i, scanEOF(n)
		}
		switch s[n] {
		case ',':
			n++
		case ']':
			return n + 1, nil
		default:
			return i, invalidCharAt(s, n, "after array value (expecting ',' or ']')")
		}
	}
}
