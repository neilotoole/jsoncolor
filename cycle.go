package jsoncolor

import (
	"reflect"
	"unsafe"
)

// Encoding a value that contains itself, such as a map holding itself,
// recursed without end, and overflowed the stack, which ends the process.
// encoding/json, before Go 1.27, counts the pointers, maps and slices it is
// inside of, and once that passes startDetectingCyclesAfter, records each
// in a set, and fails on one it is already inside of, with "encountered a
// cycle via T". The encoders here do the same, so a value nested deeply
// without a cycle still encodes, as it always has.
const startDetectingCyclesAfter = 1000

// The count, which only matters up to startDetectingCyclesAfter, is kept in
// bits of the encoder's flags that AppendFlags doesn't use, so that it
// costs no more than an addition. The encoder is passed by value, so each
// pointer, map or slice passes the count plus one to what it holds, and
// nothing needs to undo it.
const (
	cycleLevelShift             = 16
	cycleLevelUnit  AppendFlags = 1 << cycleLevelShift
	cycleLevelMask  AppendFlags = (1<<11 - 1) << cycleLevelShift
	cycleLevelLimit AppendFlags = startDetectingCyclesAfter << cycleLevelShift

	// appendInternalFlags are the bits of the encoder's flags that are its
	// own state, which callers of Append cannot set.
	appendInternalFlags = cycleLevelMask
)

// cycleKey identifies a pointer, map or slice the encoder is inside of, as
// encoding/json does: a pointer by its address and type, a map by its
// address, and a slice by its first element's address and its length.
type cycleKey struct {
	kind reflect.Kind
	ptr  unsafe.Pointer
	len  int
	typ  reflect.Type
}

// cycleSet is the set of the pointers, maps and slices that the encoder is
// inside of, past startDetectingCyclesAfter of them (see visit).
type cycleSet map[cycleKey]struct{}

// detectingCycles reports whether the encoder is inside
// startDetectingCyclesAfter pointers, maps and slices: whether the next
// one must be checked (see visit). Otherwise the caller adds cycleLevelUnit
// to its flags.
func (e encoder) detectingCycles() bool { return e.flags&cycleLevelMask >= cycleLevelLimit }

// visit records that the encoder enters the pointer, map or slice key,
// whose type is t, failing with encoding/json's error if it is inside of it
// already. The caller calls leave with key once it has encoded it.
//
// The set is carried by the encoder's Indenter. The first time visit is
// called on a path, it gives the encoder its own copy of the Indenter, or a
// disabled one if it has none, which behaves as nil does, with a new set.
// The copy indents as the original would: indentation is balanced within
// the value, and on an error the outermost Append resets the original.
func (e *encoder) visit(key cycleKey, t reflect.Type, p unsafe.Pointer) error {
	if e.indentr == nil || e.indentr.cycles == nil {
		in := &Indenter{disabled: true}
		if e.indentr != nil {
			*in = *e.indentr
		}
		in.cycles = &cycleSet{}
		e.indentr = in
	}
	cycles := *e.indentr.cycles
	if _, ok := cycles[key]; ok {
		// The error's Value is a copy: p may address a word on the stack,
		// such as that of a pointer-shaped value an interface holds.
		v := reflect.New(t).Elem()
		v.Set(reflect.NewAt(t, p).Elem())
		return &UnsupportedValueError{Value: v, Str: "encountered a cycle via " + t.String()}
	}
	cycles[key] = struct{}{}
	return nil
}

// leave records that the encoder has encoded the pointer, map or slice key
// that visit recorded.
func (e encoder) leave(key cycleKey) { delete(*e.indentr.cycles, key) }

// encodePointerVisiting is encodePointer, past startDetectingCyclesAfter:
// p is the address of a pointer whose target, ptr, has the type elem.
func (e encoder) encodePointerVisiting(b []byte, p, ptr unsafe.Pointer, elem reflect.Type, encode encodeFunc) ([]byte, error) {
	t := reflect.PointerTo(elem)
	key := cycleKey{kind: reflect.Pointer, ptr: ptr, typ: t}
	if err := e.visit(key, t, p); err != nil {
		return b, err
	}
	b, err := encode(e, b, ptr)
	e.leave(key)
	return b, err
}

// encodeSliceVisiting is encodeSlice, past startDetectingCyclesAfter.
func (e encoder) encodeSliceVisiting(b []byte, p unsafe.Pointer, size uintptr, t reflect.Type, encode encodeFunc) ([]byte, error) {
	s := (*slice)(p)
	key := cycleKey{kind: reflect.Slice, ptr: s.data, len: s.len}
	if err := e.visit(key, t, p); err != nil {
		return b, err
	}
	b, err := e.encodeArray(b, s.data, s.len, size, t, encode)
	e.leave(key)
	return b, err
}
