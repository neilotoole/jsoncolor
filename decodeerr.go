package jsoncolor

import "errors"

// stopsDecoding reports whether err, from decoding a value, stops the
// decoding of the input. As in Go 1.27's encoding/json, only a syntax
// error, a value nested too deeply, and a *stopError do: an object decoded
// into a struct with json/v2's format option, or what encoding/json treats
// as a syntax or I/O error from a value's own decoding method (see
// methodErr). Any other error, such as an *UnmarshalTypeError, an unknown
// field with DisallowUnknownFields, or another error from a decoding
// method, is recorded by the object or array the value is in, which
// decodes the rest of its members, and returns the first such error once
// it's done (#129). The value is left as it was, or as far as its decoding
// got.
//
// A decoder that returns such an error returns with it the input after
// its value, as it does without an error.
//
// The type of err itself decides, not that of an error it wraps: a value's
// method may return a *SyntaxError, in a *methodError, and an
// *UnmarshalTypeError may wrap one.
func stopsDecoding(err error) bool {
	switch err.(type) { //nolint:errorlint // only the error itself decides
	case *SyntaxError, *decodeDepthError, *stopError:
		return true
	}
	return false
}

// stopError holds err, an error that stops the decoding (see
// stopsDecoding) other than one in the input, which Parse returns. The
// decoders of objects and arrays add the path of a member to err (see
// withTypeErrorPath).
//
// Unless override is set, err gives way to an error recorded before it,
// which is returned in its place (see giveWay): encoding/json reports the
// error for the format option only if there is no earlier one. A syntax or
// I/O error from a decoding method overrides an earlier error, as one in
// the input does.
type stopError struct {
	err      error
	override bool
}

func (e *stopError) Error() string { return e.err.Error() }

// giveWay returns err, from a member of an object or array, which stops
// its decoding, or, if err gives way to an earlier error (see stopError)
// and first, the first error from a member before it, is set, first in
// its place, still stopping the decoding. err has the member's part of the
// path already, which first, with its own, doesn't get.
func giveWay(err, first error) error {
	if givesWay(err, first) {
		e, _ := err.(*stopError) //nolint:errorlint // internal type, never wrapped
		e.err = first
		return e
	}
	return err
}

// givesWay reports whether giveWay returns first in place of err.
func givesWay(err, first error) bool {
	e, ok := err.(*stopError) //nolint:errorlint // internal type, never wrapped
	return ok && !e.override && first != nil
}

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
	var kind string
	switch {
	case len(v) == 0, v[0] == '"':
		kind = valueString
	case v[0] == 'n':
		kind = literalNull
	default:
		kind = jsonKindName(v[0])
	}
	return unmarshalTypeErrorWithReason(&UnmarshalTypeError{Value: kind, Type: st.typ},
		"cannot set embedded pointer to unexported struct type")
}
