package jsoncolor_test

import (
	"bytes"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// pcP is a pointer type that refers to itself.
type pcP *pcP

// pcA to pcD are pointer types that refer to each other in a cycle of four.
type (
	pcA *pcB
	pcB *pcC
	pcC *pcD
	pcD *pcA
)

// pcChain returns 1 behind n distinct pointers, each held by an any.
func pcChain(n int) any { return pcChainAround(1, n) }

// pcChainAround returns v behind n distinct pointers, each held by an any.
func pcChainAround(v any, n int) any {
	for range n {
		x := v
		v = &x
	}
	return v
}

// pcNest returns v inside n arrays.
func pcNest(v any, n int) any {
	for range n {
		v = []any{v}
	}
	return v
}

// TestMarshal_ShallowPointerCycle verifies that a value that contains itself
// through pointers and interfaces alone fails with an *UnsupportedValueError
// at any depth, as it did in v0.10.2. Such a cycle opens no JSON objects or
// arrays, and Go 1.27's encoding/json looks for cycles only past 1000 of
// them, so it overflows the stack, which ends the process; past that depth,
// TestMarshal_DepthMatchesStdlib checks that jsoncolor fails as it does.
func TestMarshal_ShallowPointerCycle(t *testing.T) {
	var selfAny any
	selfAny = &selfAny
	var selfP pcP
	selfP = &selfP
	var pingAny, pongAny any
	pingAny, pongAny = &pongAny, &pingAny
	var viaPtr any
	ptr := &viaPtr
	viaPtr = &ptr

	tests := []struct {
		name    string
		v       any
		wantVia string
	}{
		{"any", selfAny, "*interface {}"},
		{"any_value_ptr", selfAny, "*interface {}"},
		{"any_pointer", &selfAny, "*interface {}"},
		{"named_pointer", selfP, "jsoncolor_test.pcP"},
		{"mutual", pingAny, "*interface {}"},
		{"pointer_to_pointer", viaPtr, "**interface {}"},
		{"in_struct", struct{ A any }{selfAny}, "*interface {}"},
		{"in_slice", []any{1, selfAny}, "*interface {}"},
		{"in_map", map[string]any{"x": selfAny}, "*interface {}"},
		{"nested", pcNest(selfAny, 999), "*interface {}"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := jsoncolor.Marshal(tc.v)
			var uv *jsoncolor.UnsupportedValueError
			require.ErrorAs(t, err, &uv)
			require.Equal(t, "encountered a cycle via "+tc.wantVia, uv.Str)
			require.True(t, uv.Value.IsValid(), "Value set")
			require.Equal(t, tc.wantVia, uv.Value.Type().String())
			if tc.name == "any_value_ptr" {
				require.Equal(t, unsafe.Pointer(&selfAny), uv.Value.UnsafePointer())
			}

			var buf bytes.Buffer
			enc := jsoncolor.NewEncoder(&buf)
			enc.SetColors(jsoncolor.DefaultColors())
			enc.SetIndent("", "  ")
			require.ErrorAs(t, enc.Encode(tc.v), &uv)
			require.Equal(t, "encountered a cycle via "+tc.wantVia, uv.Str)

			// The Encoder still works.
			buf.Reset()
			require.NoError(t, enc.Encode([]int{1}))
		})
	}
}

// TestMarshal_ShallowPointerChain verifies that a long chain of distinct
// pointers that isn't a cycle still encodes at shallow depth, as in
// encoding/json, up to the 8191 pointers in a row past which jsoncolor gives
// up rather than risk a cycle it can't see.
func TestMarshal_ShallowPointerChain(t *testing.T) {
	got, err := jsoncolor.Marshal(pcChain(8190))
	require.NoError(t, err)
	require.Equal(t, "1", string(got))

	// An array between two chains starts the count again.
	got, err = jsoncolor.Marshal(pcChainAround([]any{pcChain(8000)}, 8000))
	require.NoError(t, err)
	require.Equal(t, "[1]", string(got))

	got, err = jsoncolor.Marshal(map[string]any{"a": pcChain(8000), "b": pcChain(8000)})
	require.NoError(t, err)
	require.Equal(t, `{"a":1,"b":1}`, string(got))

	_, err = jsoncolor.Marshal(pcChain(8191))
	var uv *jsoncolor.UnsupportedValueError
	require.ErrorAs(t, err, &uv)
	require.Equal(t, "jsoncolor: too many pointers in a row", uv.Str)

	_, err = jsoncolor.Marshal(pcChain(9000))
	require.ErrorAs(t, err, &uv)
	require.Equal(t, "jsoncolor: too many pointers in a row", uv.Str)
	require.False(t, uv.Value.IsValid(), "Value unset")
}

// TestMarshal_MapKeyPointerCycle verifies that a map key that refers to
// itself through pointers and interfaces alone fails as such a value does,
// where encoding/json follows it until the stack overflows, and that a long
// chain of distinct pointers in a key is followed as in a value.
func TestMarshal_MapKeyPointerCycle(t *testing.T) {
	var selfAny any
	selfAny = &selfAny
	var selfP pcP
	selfP = &selfP
	var a pcA
	var b pcB
	var c pcC
	var d pcD
	a, b, c, d = &b, &c, &d, &a

	tests := []struct {
		name    string
		v       any
		wantVia string
	}{
		{"named_pointer", map[pcP]int{selfP: 1}, "jsoncolor_test.pcP"},
		// 8190 isn't a multiple of 4: the cycle is named from the key in.
		{"cycle_of_four", map[pcA]int{a: 1}, "jsoncolor_test.pcA"},
		{"any", map[any]int{selfAny: 1}, "*interface {}"},
		{"any_nested", struct{ M map[any]int }{map[any]int{"a": 1, selfAny: 2}}, "*interface {}"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := jsoncolor.Marshal(tc.v)
			var uv *jsoncolor.UnsupportedValueError
			require.ErrorAs(t, err, &uv)
			require.Equal(t, "encountered a cycle via "+tc.wantVia, uv.Str)
			require.True(t, uv.Value.IsValid(), "Value set")
		})
	}

	got, err := jsoncolor.Marshal(map[any]int{pcChain(8190): 1})
	require.NoError(t, err)
	require.Equal(t, `{"1":1}`, string(got))

	_, err = jsoncolor.Marshal(map[any]int{pcChain(8191): 1})
	var uv *jsoncolor.UnsupportedValueError
	require.ErrorAs(t, err, &uv)
	require.Equal(t, "jsoncolor: too many pointers in a row", uv.Str)
}
