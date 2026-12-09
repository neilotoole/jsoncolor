package jsoncolor

import (
	"errors"
	"strings"
)

// pathTypeError holds an *UnmarshalTypeError from decoding a value nested
// in JSON objects and arrays, with the parts of the path to it that the
// decoders of those objects and arrays add on its way out, innermost first
// (see withTypeErrorPath). Parse writes them into the error once (see
// finishTypeErrorPath): adding to its Struct and Field at every level, as
// the decoders once did, took time quadratic in the depth.
type pathTypeError struct {
	err   *UnmarshalTypeError
	parts []typeErrorPart

	// outer, if set, is the error to return, which wraps err, such as the
	// *causeError for a base64 error without the jsonv2 experiment.
	outer error
}

// typeErrorPart is the part of an *UnmarshalTypeError's path that one
// object or array adds: its Struct is wrapped in structPrefix and
// structSuffix, and its Field follows field and a dot.
type typeErrorPart struct {
	structPrefix, structSuffix, field string
}

func (p *pathTypeError) Error() string { return p.finish().Error() }

// hasTypeErrorPath reports whether withTypeErrorPath adds a path to err:
// whether it is or holds an *UnmarshalTypeError of jsoncolor's own, not
// one a value's decoding method returned, which is in a *methodError.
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

// withTypeErrorPath returns err, an error from decoding a member of a JSON
// object or array, with the part of the path that the object or array adds
// to an *UnmarshalTypeError (see typeErrorPart), if err has one (see
// hasTypeErrorPath).
func withTypeErrorPath(err error, structPrefix, structSuffix, field string) error {
	if e, ok := err.(*stopError); ok { //nolint:errorlint // internal type, never wrapped
		e.err = withTypeErrorPath(e.err, structPrefix, structSuffix, field)
		return e
	}
	part := typeErrorPart{structPrefix: structPrefix, structSuffix: structSuffix, field: field}
	if p, ok := err.(*pathTypeError); ok { //nolint:errorlint // internal type, never wrapped
		p.parts = append(p.parts, part)
		return p
	}
	var e *UnmarshalTypeError
	if !errors.As(err, &e) {
		return err
	}
	p := &pathTypeError{err: e, parts: []typeErrorPart{part}}
	if e != err { //nolint:errorlint // whether err is e itself or wraps it
		p.outer = err
	}
	return p
}

// finish writes the path into the error, and returns the error to return:
// the *UnmarshalTypeError, or the error that wraps it.
func (p *pathTypeError) finish() error {
	if len(p.parts) != 0 {
		p.write()
	}
	if p.outer != nil {
		return p.outer
	}
	return p.err
}

// write writes the path into the *UnmarshalTypeError.
func (p *pathTypeError) write() {
	var s, f strings.Builder
	for i := len(p.parts) - 1; i >= 0; i-- {
		s.WriteString(p.parts[i].structPrefix)
	}
	s.WriteString(p.err.Struct)
	for _, part := range p.parts {
		s.WriteString(part.structSuffix)
	}
	for i := len(p.parts) - 1; i >= 0; i-- {
		f.WriteString(p.parts[i].field)
		f.WriteByte('.')
	}
	f.WriteString(p.err.Field)
	p.err.Struct, p.err.Field = s.String(), f.String()
	p.parts = nil
}

// finishTypeErrorPath returns err, or, if it is a *pathTypeError, the
// error it holds, with the path written into it (see finish).
func finishTypeErrorPath(err error) error {
	if p, ok := err.(*pathTypeError); ok { //nolint:errorlint // internal type, never wrapped
		return p.finish()
	}
	return err
}
