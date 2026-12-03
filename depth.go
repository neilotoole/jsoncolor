package jsoncolor

import (
	"reflect"
	"unsafe"
)

// As of Go 1.27, encoding/json fails to encode a value nested more than
// maxDepth JSON objects and arrays deep, and once the nesting passes
// startDetectingCyclesAfter it tracks the pointers, maps and slices being
// encoded, failing on a cycle instead of recursing without end. The
// encoders here do the same.
const (
	maxDepth                  = 10000
	startDetectingCyclesAfter = 1000
)

// The encoder's depth, the number of JSON objects and arrays open around
// the value being encoded, is kept in bits of its flags that AppendFlags
// does not use, so that the encoder, which is passed by value to every
// encodeFunc, stays three words. The 14 bits hold depths up to 16383, past
// maxDepth+1, the most enter allows.
const (
	depthShift             = 16
	depthUnit  AppendFlags = 1 << depthShift
	depthMask  AppendFlags = (1<<14 - 1) << depthShift
)

// depth returns the number of JSON objects and arrays open around the value
// being encoded.
func (e encoder) depth() int { return int(e.flags&depthMask) >> depthShift }

// detectingCycles reports whether the encoder is deep enough that pointers,
// maps and slices record themselves on errors; see withVisit.
func (e encoder) detectingCycles() bool {
	return e.flags&depthMask >= startDetectingCyclesAfter<<depthShift
}

// enter records that the encoder is about to open a JSON object or array at
// the end of b, failing with encoding/json's error if that is one level too
// many. It is called on the encoder that is passed on to the container's
// members, so that they see the new depth.
func (e *encoder) enter(b []byte) error {
	if e.flags += depthUnit; e.flags&depthMask > maxDepth<<depthShift {
		return &depthError{out: append([]byte(nil), b...), extra: 1}
	}
	return nil
}

// depthError reports a value nested more than maxDepth deep. Like
// keyNameError, it is completed by the outermost Append, which knows where
// the output began: encoding/json reports the offset just past the opening
// '{' or '[' that was one too many, in its compact output.
//
// A cyclic value always ends in a depthError. encoding/json reports a cycle
// sooner, as an *UnsupportedValueError naming the first pointer, map or
// slice it meets again past depth startDetectingCyclesAfter. So the
// encoders, from that depth, record in visits each such value that the
// error unwinds through, innermost first, and finishError looks among them
// for that first repeat.
type depthError struct {
	out   []byte // the output before the value holding that '{' or '['
	extra int    // the offset of the byte just past it, from the end of out

	// When method is set, the depth was exceeded in the output of that
	// method of v, or of a RawMessage, which encoding/json reports as a
	// *MarshalerError wrapping the *SyntaxError.
	v      reflect.Value
	method string

	visits []reflect.Value
}

func (e *depthError) Error() string { return "exceeded max depth" }

// withVisit records v, a pointer, map or slice that err, if it is a
// depthError, unwinds through. The encoders call it only past depth
// startDetectingCyclesAfter, on their error paths.
func withVisit(err error, v reflect.Value) error {
	if de, ok := err.(*depthError); ok { //nolint:errorlint // internal type, never wrapped
		de.visits = append(de.visits, v)
	}
	return err
}

// cycleError returns the error encoding/json returns for a cyclic value, if
// the values that e unwound through repeat, or nil. encoding/json tracks
// values by type, address and, for a slice, length, from the outermost in.
func (e *depthError) cycleError() error {
	type seenPointer struct {
		typ reflect.Type
		ptr unsafe.Pointer
		len int
	}
	seen := make(map[seenPointer]struct{}, len(e.visits))
	for i := len(e.visits) - 1; i >= 0; i-- {
		v := e.visits[i]
		k := seenPointer{typ: v.Type(), ptr: v.UnsafePointer()}
		if v.Kind() == reflect.Slice {
			k.len = v.Len()
		}
		if _, ok := seen[k]; ok {
			return &UnsupportedValueError{Value: v, Str: "encountered a cycle via " + v.Type().String()}
		}
		seen[k] = struct{}{}
	}
	return nil
}

// visitedPointer returns the pointer of type t whose target is q, for
// withVisit.
func visitedPointer(t reflect.Type, q unsafe.Pointer) reflect.Value {
	return reflect.NewAt(t, unsafe.Pointer(&q)).Elem()
}

// constructMapCycleEncodeFunc returns encode, for maps of type t, recording
// the map on errors past depth startDetectingCyclesAfter; see depthError. A
// map whose values hold no references cannot be part of a cycle, and its
// encode is returned unchanged.
func constructMapCycleEncodeFunc(t reflect.Type, encode encodeFunc) encodeFunc {
	switch t.Elem().Kind() { //nolint:exhaustive // only kinds that can refer back
	case reflect.Interface, reflect.Pointer, reflect.Map, reflect.Slice, reflect.Array, reflect.Struct:
	default:
		return encode
	}
	return func(e encoder, b []byte, p unsafe.Pointer) ([]byte, error) {
		if !e.detectingCycles() {
			return encode(e, b, p)
		}
		var err error
		if b, err = encode(e, b, p); err != nil {
			err = withVisit(err, visitedPointer(t, *(*unsafe.Pointer)(p)))
		}
		return b, err
	}
}

// rawDepthError reports whether the JSON value s, written in an encoder
// at depth e.depth(), would nest more than maxDepth deep, returning the
// error to complete if so. b is the output before s.
func (e encoder) rawDepthError(b, s []byte, v reflect.Value, method string) error {
	room := maxDepth - e.depth()
	if len(s) <= 2*room {
		// Every level takes at least two bytes, so s cannot be too deep.
		return nil
	}
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"':
			for i++; i < len(s) && s[i] != '"'; i++ {
				if s[i] == '\\' {
					i++
				}
			}
		case '{', '[':
			if depth++; depth > room {
				return &depthError{
					out:    append([]byte(nil), b...),
					extra:  compactLen(s[:i], nil) + 1,
					v:      v,
					method: method,
				}
			}
		case '}', ']':
			depth--
		}
	}
	return nil
}

// newMaxDepthError returns the *SyntaxError that encoding/json returns for
// a value nested too deeply. SyntaxError's message is unexported, with no
// constructor, so it is set by name through reflect, as for MarshalerError;
// should a future Go release rename it, the error still carries the offset.
func newMaxDepthError(offset int64) *SyntaxError {
	se := &SyntaxError{Offset: offset}
	f := reflect.ValueOf(se).Elem().FieldByName("msg")
	if f.IsValid() && f.Kind() == reflect.String {
		reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().SetString("exceeded max depth")
	}
	return se
}
