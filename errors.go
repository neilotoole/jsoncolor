package jsoncolor

import (
	"errors"
	"reflect"
)

// pathTypeError holds an *UnmarshalTypeError of jsoncolor's own, from
// decoding a value nested in JSON objects and arrays, with what Parse needs
// to complete it as encoding/json (Go 1.27) does (see finishTypeErrorPath):
//
//   - tokens is the path to the value, one token for each object member and
//     array element it is in, innermost first: the member's name as in the
//     input, or the element's index. They are the tokens of a JSON pointer,
//     which encoding/json's Field holds, joined by dots.
//   - at is the input after the point that the error's Offset gives, which
//     the innermost object or array that holds the value records (see
//     typeErrorAt): just past the value, or past the '{' or '[' that opens
//     it if it's an object or array, as encoding/json reports it.
//
// The decoders of the objects and arrays add the tokens on the error's way
// out, and Parse writes them into the error once: adding to its Field at
// every level took time quadratic in the depth.
type pathTypeError struct {
	err    *UnmarshalTypeError
	tokens []string
	at     []byte
	hasAt  bool

	// outer, if set, is the error to return, which wraps err, such as the
	// *causeError for a base64 error without the jsonv2 experiment.
	outer error
}

func (p *pathTypeError) Error() string { return p.err.Error() }

// hasTypeErrorPath reports whether err is or holds an *UnmarshalTypeError of
// jsoncolor's own, to which typeErrorAt and withTypeErrorPath add: not one a
// value's decoding method returned, which is in a *methodError.
func hasTypeErrorPath(err error) bool {
	switch e := err.(type) { //nolint:errorlint // internal types, never wrapped
	case *pathTypeError:
		return true
	case *stopError:
		return hasTypeErrorPath(e.err)
	}
	var e *UnmarshalTypeError
	return errors.As(err, &e)
}

// typedError returns err, from decoding a value of type t, as encoding/json
// gives it for that type. The decoders of bools, numbers and strings, and
// of Number, are shared by every type of their kind, so the object or array
// the value is in, which knows t, applies it, only when decoding fails:
//
//   - A Number's error, as for a decoding method's (see methodError), with
//     no path or offset: in Go 1.27, Number has UnmarshalJSONFrom, and
//     encoding/json returns its errors as they are.
//   - A defined type of a basic kind, such as type N int64, in place of
//     its kind's own type in the *UnmarshalTypeError.
func typedError(err error, t reflect.Type) error {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch {
	case t == numberType:
		if _, ok := err.(*methodError); !ok && !stopsDecoding(err) { //nolint:errorlint // internal type, never wrapped
			return &methodError{err: err}
		}
	case t.PkgPath() != "" && isBasicKind(t.Kind()):
		var e *UnmarshalTypeError
		if errors.As(err, &e) && e.Type != nil && e.Type.Kind() == t.Kind() && e.Type.PkgPath() == "" {
			e.Type = t
		}
	}
	return err
}

// isBasicKind reports whether k is the kind of a bool, a number or a
// string.
func isBasicKind(k reflect.Kind) bool {
	return k == reflect.Bool || k == reflect.String || k == reflect.Float32 || k == reflect.Float64 ||
		isIntKind(k) || isUintKind(k)
}

// errorAt returns the input after the point that encoding/json gives as the
// Offset of an error for value, the JSON value at the start of v, which r
// follows: past the '{' or '[' that opens an object or array, and past
// any other value.
func errorAt(v, r []byte) []byte {
	if len(v) != 0 && (v[0] == '{' || v[0] == '[') {
		return v[1:]
	}
	return r
}

// typeErrorAt returns err, if it is or holds an *UnmarshalTypeError of
// jsoncolor's own (see hasTypeErrorPath), in a *pathTypeError that records
// at, the input after the point its Offset gives, if it has none yet.
// Otherwise it returns err.
func typeErrorAt(err error, at []byte) error {
	switch e := err.(type) { //nolint:errorlint // internal types, never wrapped
	case *stopError:
		e.err = typeErrorAt(e.err, at)
		return e
	case *pathTypeError:
		if !e.hasAt {
			e.at, e.hasAt = at, true
		}
		return e
	}
	var e *UnmarshalTypeError
	if !errors.As(err, &e) {
		return err
	}
	p := &pathTypeError{err: e, at: at, hasAt: true}
	if e != err { //nolint:errorlint // whether err is e itself or wraps it
		p.outer = err
	}
	return p
}

// withTypeErrorPath returns err, an error from decoding a member of a JSON
// object or array, with token, the member's name or the element's index,
// added to the path of an *UnmarshalTypeError of jsoncolor's own, if err
// holds one (see pathTypeError), and at recorded as for typeErrorAt.
func withTypeErrorPath(err error, token string, at []byte) error {
	switch e := typeErrorAt(err, at).(type) { //nolint:errorlint // internal types, never wrapped
	case *stopError:
		e.err = withTypeErrorPath(e.err, token, at)
		return e
	case *pathTypeError:
		e.tokens = append(e.tokens, token)
		return e
	default:
		return e
	}
}

// finish writes the path and offset into the error, and returns the error
// to return: the *UnmarshalTypeError, or the error that wraps it. root is
// the type of the decoding's target, and input the input that its decoding
// began at, base bytes into the stream.
func (p *pathTypeError) finish(root reflect.Type, input []byte, base int64) error {
	e := p.err
	if p.hasAt && e.Offset == 0 {
		e.Offset = base + int64(len(input)-len(p.at))
	}
	if len(p.tokens) != 0 {
		// As in encoding/json: the name of the root type, after one
		// pointer, and the path as a JSON pointer, with dots for slashes.
		// An error from a decoding method's own decoder has a path within
		// its value already, which follows.
		if root != nil && root.Kind() == reflect.Pointer {
			root = root.Elem()
		}
		if root != nil {
			e.Struct = root.Name()
		}
		var f []byte
		for i := len(p.tokens) - 1; i >= 0; i-- {
			if i != len(p.tokens)-1 {
				f = append(f, '.')
			}
			f = appendPointerToken(f, p.tokens[i])
		}
		if e.Field != "" {
			f = append(f, '.')
			f = append(f, e.Field...)
		}
		e.Field = string(f)
	}
	p.tokens, p.at, p.hasAt = nil, nil, false
	if p.outer != nil {
		return p.outer
	}
	return e
}

// finishTypeErrorPath returns err, or, if it is a *pathTypeError, the error
// it holds, with the path and offset written into it (see finish).
func finishTypeErrorPath(err error, root reflect.Type, input []byte, base int64) error {
	if p, ok := err.(*pathTypeError); ok { //nolint:errorlint // internal type, never wrapped
		return p.finish(root, input, base)
	}
	return err
}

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
