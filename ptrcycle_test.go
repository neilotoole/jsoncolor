package jsoncolor_test

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// pcP is a pointer type that refers to itself.
type pcP *pcP

// pcChain returns 1 behind n distinct pointers, each held by an any.
func pcChain(n int) any {
	var v any = 1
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
	got, err := jsoncolor.Marshal(pcChain(8000))
	require.NoError(t, err)
	require.Equal(t, "1", string(got))

	got, err = jsoncolor.Marshal(map[string]any{"a": pcChain(8000), "b": pcChain(8000)})
	require.NoError(t, err)
	require.Equal(t, `{"a":1,"b":1}`, string(got))

	_, err = jsoncolor.Marshal(pcChain(9000))
	var uv *jsoncolor.UnsupportedValueError
	require.ErrorAs(t, err, &uv)
	require.Equal(t, "jsoncolor: too many pointers in a row", uv.Str)
	require.False(t, uv.Value.IsValid(), "Value unset")
}
