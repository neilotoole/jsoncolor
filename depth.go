package jsoncolor

import (
	stdjson "encoding/json"
	"errors"
	"io"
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
//
// A cycle can also run through pointers and interfaces alone (c = &c, for an
// any c), which opens no containers and so never reaches maxDepth, nor, if
// it starts shallower, startDetectingCyclesAfter. The encoder therefore
// also counts, in bits 3 to 15, the pointers followed since the last
// container opened, at any depth, and fails once 8191 are followed in a
// row; see hop.
const (
	depthShift             = 16
	depthUnit  AppendFlags = 1 << depthShift
	depthMask  AppendFlags = (1<<14 - 1) << depthShift

	hopShift             = 3
	hopUnit  AppendFlags = 1 << hopShift
	hopMask  AppendFlags = (1<<13 - 1) << hopShift

	// internalFlags are the flag bits that are the encoder's own state,
	// which callers of Append cannot set.
	internalFlags = depthMask | hopMask | writableCopy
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
	if e.flags = e.flags&^hopMask + depthUnit; e.flags&depthMask > maxDepth<<depthShift {
		return &depthError{out: append([]byte(nil), b...), extra: 1}
	}
	return nil
}

// enterMaybeEmpty is enter for a map with n members. As in encoding/json,
// an empty map in output without whitespace (not indented) is written
// without checking the depth, so it is accepted one level past maxDepth.
func (e *encoder) enterMaybeEmpty(b []byte, n int) error {
	if n == 0 && !e.indentr.enabled() {
		return nil
	}
	return e.enter(b)
}

// hop records that the encoder is following a pointer, failing once it has
// followed as many in a row, with no container opened between them, as its
// 13 bits count (8191). A chain that long is in practice a cycle, which
// finishError finds among the pointers the error unwinds through.
// encoding/json follows such a chain until it is past depth
// startDetectingCyclesAfter, and so overflows the stack on a cycle that
// starts shallower; jsoncolor fails on it as on one past that depth, as
// v0.10.2 did.
func (e *encoder) hop() error {
	if e.flags += hopUnit; e.flags&hopMask == hopMask {
		return &depthError{chain: true}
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

	// chain reports that the error came from hop rather than enter: too
	// many pointers in a row rather than too many containers.
	chain bool

	// syntax, when set, is not about depth: the output of method was
	// invalid, at syntax.Offset within it. Like the depth, encoding/json
	// reports it at its offset in the output as a whole, so it is
	// completed in the same way.
	syntax *SyntaxError
}

// methodSyntaxError returns serr, the error for the invalid output of v's
// MarshalJSON method, or invalid RawMessage v, written after b, for Append
// to complete; see depthError.syntax.
func methodSyntaxError(b []byte, serr error, v reflect.Value) error {
	var se *SyntaxError
	if errors.As(serr, &se) {
		return &depthError{out: append([]byte(nil), b...), syntax: se, v: v, method: "MarshalJSON"}
	}
	return marshalerError(v, serr, "MarshalJSON")
}

func (e *depthError) Error() string { return maxDepthMessage }

// maxDepthMessage is the message of encoding/json's *SyntaxError for a value
// nested too deeply.
const maxDepthMessage = "exceeded max depth"

// withVisit records v, a pointer, map or slice that err, if it is a
// depthError, unwinds through. The encoders call it on their error paths,
// past depth startDetectingCyclesAfter, and for pointers, below it too for
// an error from hop (see isPointerChainError).
func withVisit(err error, v reflect.Value) error {
	if de, ok := err.(*depthError); ok { //nolint:errorlint // internal type, never wrapped
		de.visits = append(de.visits, v)
	}
	return err
}

// isPointerChainError reports whether err is hop's error, for too many
// pointers in a row.
func isPointerChainError(err error) bool {
	de, ok := err.(*depthError) //nolint:errorlint // internal type, never wrapped
	return ok && de.chain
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
			// As in Go 1.27.5's encoding/json, Value is the pointer, map
			// or slice found again (golang.org/issue/82079); Go 1.27.0 to
			// 1.27.4's default encoding/json leaves it unset.
			return &UnsupportedValueError{
				Value: reflect.ValueOf(v.Interface()),
				Str:   "encountered a cycle via " + v.Type().String(),
			}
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
// error to complete if so. b is the output before s, and s is the value as
// MarshalJSON returned it, or the RawMessage: encoding/json reports the
// offset within it in its own bytes, whitespace and unescaped HTML
// characters included, even though the output is compacted and escaped.
// Unless invalid is set, s is scanned only if it is long enough to be too
// deep if it is valid JSON.
func (e encoder) rawDepthError(b, s []byte, v reflect.Value, method string, invalid bool) error {
	room := maxDepth - e.depth()
	if !invalid && len(s) <= 2*room {
		// Every level of valid JSON takes at least two bytes, so s cannot
		// be too deep. (Nor can parsing it, invalid or not, overflow the
		// stack.)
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
					extra:  i + 1,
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

// marshalerToDepthOffset corrects the offset in err, a depthError for the
// output of the MarshalJSONTo method of x, to the one encoding/json
// reports: the offset in what the method wrote, which, unlike the stdlib
// encoder's output that rawDepthError scanned, may hold whitespace and
// unescaped HTML characters. That is known only to encoding/json, so the
// method is called again, this once, through encoding/json, nested in as
// many arrays as the encoder is deep, so that it fails as it would in
// place; its offset, less those arrays' bytes, is the one to report. If it
// does not fail the same way (a method whose output varies), the offset
// rawDepthError computed stands.
func (e encoder) marshalerToDepthOffset(err error, x any, stringTag bool) error {
	de, ok := err.(*depthError) //nolint:errorlint // internal type, never wrapped
	if !ok {
		return err
	}
	n := e.depth()
	html := e.flags&EscapeHTML != 0
	var replayErr error
	if stringTag {
		replayErr = marshalStringTaggedTo(io.Discard, x, html, n)
	} else {
		for range n {
			x = []any{x}
		}
		enc := stdjson.NewEncoder(io.Discard)
		enc.SetEscapeHTML(html)
		replayErr = enc.Encode(x)
	}
	// Take the offset only of the depth error: a method whose output varies
	// with where it is called can fail some other way when replayed there.
	var se *SyntaxError
	if errors.As(replayErr, &se) && se != nil && se.Error() == maxDepthMessage && se.Offset > int64(n) {
		de.extra = int(se.Offset) - n
	}
	return de
}

// newMaxDepthError returns the *SyntaxError that encoding/json returns for
// a value nested too deeply.
func newMaxDepthError(offset int64) *SyntaxError {
	return newSyntaxError(maxDepthMessage, offset)
}

// The decoder's depth, the number of JSON objects and arrays open around
// the value being decoded, is kept in bits of its flags that ParseFlags
// doesn't use, as the encoder keeps its own, so that the decoder, which is
// passed by value to every decodeFunc, stays one word. The 14 bits hold
// depths up to 16383, past maxDepth+1, the most enter allows.
const (
	decodeDepthShift            = 16
	decodeDepthUnit  ParseFlags = 1 << decodeDepthShift
	decodeDepthMask  ParseFlags = (1<<14 - 1) << decodeDepthShift
)

// decodeChecked is set in a decoder's flags, which ParseFlags doesn't use,
// while decodeInterface decodes a value it has parsed, and so checked: the
// objects and arrays nested in it aren't parsed again. (Scalars are, which
// costs little.)
const decodeChecked ParseFlags = 1 << 30

// decodeInternalFlags are the bits of a decoder's flags that are its own
// state, which callers of Parse cannot set.
const decodeInternalFlags = decodeDepthMask | decodeChecked

// depth returns the number of JSON objects and arrays open around the value
// being decoded.
func (d decoder) depth() int { return int(d.flags&decodeDepthMask) >> decodeDepthShift }

// enter returns the decoder for the members of the JSON object or array
// that b starts, one level deeper than d, failing with a *decodeDepthError
// if that is past maxDepth, as encoding/json fails.
func (d decoder) enter(b []byte) (decoder, error) {
	if d.flags += decodeDepthUnit; d.flags&decodeDepthMask > maxDepth<<decodeDepthShift {
		return d, &decodeDepthError{rest: b[1:]}
	}
	return d, nil
}

// parseValue parses the JSON value at the start of b, which is at d's
// depth.
func (d decoder) parseValue(b []byte) ([]byte, []byte, error) {
	return parseValueAt(b, d.depth())
}

// decodeDepthError reports JSON input nested more than maxDepth objects and
// arrays deep, at rest, the input just past the '{' or '[' that is one too
// many. As of Go 1.27, encoding/json fails on such input with a
// *SyntaxError whose Offset is that of rest: the outermost decoder, which
// knows where the input began, returns it (see depthSyntaxError).
//
// Without the limit, the recursion of parsing and decoding would follow
// the nesting, and input deep enough would overflow the stack, which ends
// the process.
type decodeDepthError struct{ rest []byte }

func (e *decodeDepthError) Error() string { return maxDepthMessage }

// afterError returns the input to return with err, an error from decoding
// a member of the JSON object or array at the start of input that stops
// the decoding (see stopsDecoding), where b is the input where decoding
// stopped, or a syntax error to return instead.
//
// The outermost object or array, at depth 0, parses itself to return the
// input after it. If that finds a syntax error, the error is returned
// instead, as encoding/json reports a syntax error first. A nested object
// or array returns b: its callers, and in the end the outermost, do that
// once. Parsing at every level, as each once did, took time quadratic in
// the depth. A *decodeDepthError is returned at once, at any depth (see
// isDecodeDepthError).
func (d decoder) afterError(input, b []byte, err error) ([]byte, error) {
	if d.depth() != 0 || isDecodeDepthError(err) {
		return b, nil
	}
	_, r, serr := d.parseValue(input)
	return r, serr
}

// isDecodeDepthError reports whether err is a *decodeDepthError. The
// decoders of objects and arrays, which on an error find the end of the
// value to return the input after it, return one at once instead: the
// input after a value too deep isn't needed, and finding it at every level
// of the nesting would take time quadratic in the depth.
func isDecodeDepthError(err error) bool {
	_, ok := err.(*decodeDepthError) //nolint:errorlint // internal type, never wrapped
	return ok
}

// depthSyntaxError returns err, or, if it is a *decodeDepthError about
// input, the *SyntaxError that encoding/json returns for it, whose Offset
// is base plus the offset of the error in input.
func depthSyntaxError(input []byte, base int64, err error) error {
	de, ok := err.(*decodeDepthError) //nolint:errorlint // internal type, never wrapped
	if !ok {
		return err
	}
	off := len(input) - len(de.rest)
	if off < 0 || off > len(input) {
		off = 0
	}
	return newMaxDepthError(base + int64(off))
}
