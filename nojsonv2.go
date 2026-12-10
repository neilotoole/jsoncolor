//go:build !goexperiment.jsonv2

package jsoncolor

import (
	"bytes"
	stdjson "encoding/json"
	"reflect"
	"unsafe"
)

// Without the jsonv2 experiment there are no MarshalJSONTo or
// UnmarshalJSONFrom methods to recognize; see jsonv2.go. A nil type is
// skipped wherever these are consulted.
var (
	jsonMarshalerToType     reflect.Type
	jsonUnmarshalerFromType reflect.Type
)

// unmarshalTypeErrorWithReason returns e, with reason added to its message.
// Without the jsonv2 experiment, UnmarshalTypeError has no Err field to
// hold it, so it is added by a wrapper, which unwraps to e.
func unmarshalTypeErrorWithReason(e *UnmarshalTypeError, reason string) error {
	return &reasonError{err: e, reason: reason}
}

// reasonError is an error with a reason added to its message. The message
// is made when it is asked for, so that it reflects changes to err.
type reasonError struct {
	err    *UnmarshalTypeError
	reason string
}

func (e *reasonError) Error() string { return e.err.Error() + ": " + e.reason }

func (e *reasonError) Unwrap() error { return e.err }

// unmarshalTypeErrorWithErr returns e, with err added to its message.
// Without the jsonv2 experiment, UnmarshalTypeError has no Err field to
// hold it, so it is added by a wrapper, which unwraps to both e and err.
func unmarshalTypeErrorWithErr(e *UnmarshalTypeError, err error) error {
	return &causeError{err: e, cause: err}
}

// causeError is an *UnmarshalTypeError with the error that caused it added
// to its message. The message is made when it is asked for, so that it
// reflects changes to err.
type causeError struct {
	err   *UnmarshalTypeError
	cause error
}

func (e *causeError) Error() string { return e.err.Error() + ": " + e.cause.Error() }

func (e *causeError) Unwrap() []error { return []error{e.err, e.cause} }

// methodStopError returns nil: without the jsonv2 experiment there's no
// jsontext.Decoder for a decoding method to get an error from that stops
// the decoding (see the jsonv2.go version).
func (decoder) methodStopError(any, error) error { return nil }

// constructJSONUnmarshalerFromDecodeFunc is never called without the
// jsonv2 experiment, where no type has UnmarshalJSONFrom; it returns next,
// the decoder of a value without the method.
func constructJSONUnmarshalerFromDecodeFunc(_ reflect.Type, next decodeFunc, _ bool) decodeFunc {
	return next
}

// methodSemanticError returns nil: without the jsonv2 experiment there's no
// *jsonv2.SemanticError to convert.
func methodSemanticError(any, error, ParseFlags) error { return nil }

// rawFallbackError returns nil: without the jsonv2 experiment,
// encoding/json has no catch-all fields, nor jsontext, to report an
// invalid RawMessage catch-all's error as Go 1.27 does by default, so
// jsoncolor reports its own (see the jsonv2.go version).
func (encoder) rawFallbackError(_, _ []byte, _ int) error { return nil }

// docDecoder is never made without the jsonv2 experiment, where no type
// has UnmarshalJSONFrom (see the jsonv2.go version).
type docDecoder struct{}

// newDocDecoder is never called without the jsonv2 experiment (see
// reachesUnmarshalerFrom).
func newDocDecoder([]byte, bool) *docDecoder { return nil }

// guardsInput reports false: without the jsonv2 experiment there's no
// document decoder to guard the input for (see the jsonv2.go version).
func (*docDecoder) guardsInput() bool { return false }

// marshalTo is never called without the jsonv2 experiment, where no type
// has MarshalJSONTo (see the jsonv2.go version); it writes x as
// encoding/json's Encoder does.
func marshalTo(buf *bytes.Buffer, x any, escapeHTML bool) error {
	enc := stdjson.NewEncoder(buf)
	enc.SetEscapeHTML(escapeHTML)
	if err := enc.Encode(x); err != nil {
		return err
	}
	buf.Truncate(buf.Len() - 1) // the newline
	return nil
}

// marshalerToValue returns v.Interface(): without the jsonv2 experiment, no
// type has MarshalJSONTo (see the jsonv2.go version).
func marshalerToValue(v reflect.Value, _ unsafe.Pointer, _ reflect.Type, _, _ bool) any {
	return v.Interface()
}
