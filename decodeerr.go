package jsoncolor

import "errors"

// stopsDecoding reports whether err, from decoding a value, stops the
// decoding of the input. As in Go 1.27's encoding/json, only a syntax
// error, a value nested too deeply, and an object decoded into a struct
// with json/v2's format option (see formatError) do. Any other error, such
// as an *UnmarshalTypeError, an unknown field with DisallowUnknownFields,
// or an error from a value's own decoding method, is recorded by the
// object or array the value is in, which decodes the rest of its members,
// and returns the first such error once it's done (#129). The value is
// left as it was, or as far as its decoding got.
//
// A decoder that returns such an error returns with it the input after
// its value, as it does without an error.
//
// The type of err itself decides, not that of an error it wraps: a value's
// method may return a *SyntaxError, in a *methodError, and an
// *UnmarshalTypeError may wrap one.
func stopsDecoding(err error) bool {
	switch e := err.(type) { //nolint:errorlint // only the error itself decides
	case *SyntaxError, *decodeDepthError, *formatError:
		return true
	case *pathTypeError:
		_, ok := e.outer.(*formatError) //nolint:errorlint // internal type, never wrapped
		return ok
	}
	return false
}

// formatError holds the error for an object decoded into a struct with
// json/v2's format option (see unsupportedFormat), which stops the
// decoding, as in encoding/json (see stopsDecoding). It unwraps to the
// error, so that the path of the field is added to the
// *UnmarshalTypeError in it, and Parse returns the error it holds.
type formatError struct{ err error }

func (e *formatError) Error() string { return e.err.Error() }

func (e *formatError) Unwrap() error { return e.err }

// errEmbeddedPointer is returned, with the input after the value, by the
// decoder of a field promoted through a nil pointer to an unexported
// embedded struct, which can't be allocated. The decoder of the struct the
// field is in turns it into the *UnmarshalTypeError that encoding/json
// returns (see embeddedPointerError).
var errEmbeddedPointer = errors.New("json: cannot set embedded pointer to unexported struct")

// embeddedPointerError returns the error for decoding v, a JSON value,
// into a field of the struct st promoted through a nil pointer to an
// unexported embedded struct, as encoding/json returns it.
func embeddedPointerError(v []byte, st *structType) error {
	kind := valueString
	if len(v) != 0 && v[0] != '"' {
		kind = jsonKindName(v[0])
	}
	return unmarshalTypeErrorWithReason(&UnmarshalTypeError{Value: kind, Type: st.typ},
		"cannot set embedded pointer to unexported struct type")
}
