// Copyright 2023 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE-GO file.

//go:build goexperiment.jsonv2

// This file adapts the v2_*_test.go files, Go 1.27's encoding/json tests
// for its json/v2 backend, to jsoncolor: it gives the names they use from
// package json, and from Go's internal jsontest package, jsoncolor's
// meanings. CaseName, Name and CasePos are copied from jsontest. The files
// in package json_test (the examples and v2_diff_test.go) import this
// package in place of encoding/json.

package json

import (
	stdjson "encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"reflect"
	"runtime"
	"unsafe"

	"github.com/neilotoole/jsoncolor"
)

type (
	Delim                 = jsoncolor.Delim
	InvalidUnmarshalError = jsoncolor.InvalidUnmarshalError
	Marshaler             = jsoncolor.Marshaler
	MarshalerError        = jsoncolor.MarshalerError
	Number                = jsoncolor.Number
	RawMessage            = jsoncolor.RawMessage
	SyntaxError           = jsoncolor.SyntaxError
	Token                 = jsoncolor.Token
	UnmarshalTypeError    = jsoncolor.UnmarshalTypeError
	Unmarshaler           = jsoncolor.Unmarshaler
	UnsupportedTypeError  = jsoncolor.UnsupportedTypeError
	UnsupportedValueError = jsoncolor.UnsupportedValueError
)

var (
	Compact       = jsoncolor.Compact
	HTMLEscape    = jsoncolor.HTMLEscape
	Indent        = jsoncolor.Indent
	Marshal       = jsoncolor.Marshal
	MarshalIndent = jsoncolor.MarshalIndent
	NewEncoder    = jsoncolor.NewEncoder
	Unmarshal     = jsoncolor.Unmarshal
	Valid         = jsoncolor.Valid
)

// Error types jsoncolor doesn't have, which encoding/json no longer
// returns.
type (
	InvalidUTF8Error    = stdjson.InvalidUTF8Error    //nolint:staticcheck // deprecated, as in encoding/json
	UnmarshalFieldError = stdjson.UnmarshalFieldError //nolint:staticcheck // deprecated, as in encoding/json
)

// errUnexpectedEnd is encoding/json's error for input that ends early.
var errUnexpectedEnd = errors.New("unexpected end of JSON input")

// checkValid reports whether data is valid JSON, as encoding/json checks
// it with its scanner: with jsoncolor, the error is the *SyntaxError that
// decoding data reports. Some of the tests check only this.
func checkValid(data []byte) error {
	if Valid(data) {
		return nil
	}
	return Unmarshal(data, new(RawMessage))
}

// CaseName is a case name annotated with a file and line.
type CaseName struct {
	Name  string
	Where CasePos
}

// Name annotates a case name with the file and line of the caller.
func Name(s string) (c CaseName) {
	c.Name = s
	runtime.Callers(2, c.Where.pc[:])
	return c
}

// CasePos represents a file and line number.
type CasePos struct{ pc [1]uintptr }

func (pos CasePos) String() string {
	frames := runtime.CallersFrames(pos.pc[:])
	frame, _ := frames.Next()
	return fmt.Sprintf("%s:%d", path.Base(frame.File), frame.Line)
}

// Decoder is jsoncolor's Decoder, with the Token and More methods it
// doesn't have yet (#135), which fail, so that the tests that use them
// build. knownDiffs lists those tests. FuzzDecoderToken, which only calls
// Token, is skipped until #135 is done.
type Decoder struct{ *jsoncolor.Decoder }

// NewDecoder returns a Decoder that reads from r.
func NewDecoder(r io.Reader) *Decoder { return &Decoder{jsoncolor.NewDecoder(r)} }

// errNoToken is Decoder.Token's error.
var errNoToken = errors.New("jsoncolor: Decoder has no Token method (#135)")

// Token fails with errNoToken.
func (*Decoder) Token() (Token, error) { return nil, errNoToken }

// More reports false.
func (*Decoder) More() bool { return false }

// newMarshalerError returns a *MarshalerError for err from a method of t,
// whose name, sourceFunc, is unexported, as the literals in Go's tests set
// it.
func newMarshalerError(t reflect.Type, err error, sourceFunc string) *MarshalerError {
	e := &MarshalerError{Type: t, Err: err}
	f := reflect.ValueOf(e).Elem().FieldByName("sourceFunc")
	reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().SetString(sourceFunc)
	return e
}

// newSyntaxError returns a *SyntaxError with the message msg, which is
// unexported, and offset.
func newSyntaxError(msg string, offset int64) *SyntaxError {
	se := &SyntaxError{Offset: offset}
	f := reflect.ValueOf(se).Elem().FieldByName("msg")
	reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().SetString(msg)
	return se
}
