//go:build !goexperiment.jsonv2

package jsoncolor

import "reflect"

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
