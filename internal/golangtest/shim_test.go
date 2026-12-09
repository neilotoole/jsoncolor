// Copyright 2023 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE-GO file.

//go:build goexperiment.jsonv2

// This file adapts v2_decode_test.go, Go 1.27's encoding/json decode tests
// for its json/v2 backend, to jsoncolor: it gives the names that file uses
// from package json, and from Go's internal jsontest package, jsoncolor's
// meanings. CaseName, Name and CasePos are copied from jsontest.

package json

import (
	stdjson "encoding/json"
	"errors"
	"fmt"
	"path"
	"reflect"
	"runtime"
	"unsafe"

	"github.com/neilotoole/jsoncolor"
)

type (
	Decoder               = jsoncolor.Decoder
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
	Marshal       = jsoncolor.Marshal
	MarshalIndent = jsoncolor.MarshalIndent
	NewDecoder    = jsoncolor.NewDecoder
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

// newSyntaxError returns a *SyntaxError with the message msg, which is
// unexported, and offset.
func newSyntaxError(msg string, offset int64) *SyntaxError {
	se := &SyntaxError{Offset: offset}
	f := reflect.ValueOf(se).Elem().FieldByName("msg")
	reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().SetString(msg)
	return se
}
