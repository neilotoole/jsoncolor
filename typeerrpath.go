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
}

// typeErrorPart is the part of an *UnmarshalTypeError's path that one
// object or array adds: its Struct is wrapped in structPrefix and
// structSuffix, and its Field follows field and a dot.
type typeErrorPart struct {
	structPrefix, structSuffix, field string
}

func (p *pathTypeError) Error() string { return p.finish().Error() }

// withTypeErrorPath returns err, an error from decoding a member of a JSON
// object or array, with the part of the path that the object or array adds
// to an *UnmarshalTypeError (see typeErrorPart). The path is added only to
// an error of jsoncolor's own, not to one a value's decoding method
// returned, which is a *methodError.
func withTypeErrorPath(err error, structPrefix, structSuffix, field string) error {
	part := typeErrorPart{structPrefix: structPrefix, structSuffix: structSuffix, field: field}
	switch e := err.(type) { //nolint:errorlint // jsoncolor's own errors, never wrapped
	case *pathTypeError:
		e.parts = append(e.parts, part)
		return e
	case *UnmarshalTypeError:
		return &pathTypeError{err: e, parts: []typeErrorPart{part}}
	}
	// An *UnmarshalTypeError within another error gets the part in place.
	var e *UnmarshalTypeError
	if errors.As(err, &e) {
		e.Struct = structPrefix + e.Struct + structSuffix
		e.Field = field + "." + e.Field
	}
	return err
}

// finish writes the path into the error, and returns it.
func (p *pathTypeError) finish() *UnmarshalTypeError {
	if len(p.parts) == 0 {
		return p.err
	}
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
	return p.err
}

// finishTypeErrorPath returns err, or, if it is a *pathTypeError, the
// *UnmarshalTypeError it holds, with the path written into it.
func finishTypeErrorPath(err error) error {
	if p, ok := err.(*pathTypeError); ok { //nolint:errorlint // internal type, never wrapped
		return p.finish()
	}
	return err
}
