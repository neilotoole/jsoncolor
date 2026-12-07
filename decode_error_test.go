package jsoncolor_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// TestUnmarshal_InterfaceKeepsPointerOnError checks that decoding into an
// interface holding a non-nil pointer keeps the pointer when the decoding
// fails, as encoding/json does, rather than clearing the interface.
func TestUnmarshal_InterfaceKeepsPointerOnError(t *testing.T) {
	type S struct{ X int }
	type F struct {
		X int `json:"x,format:foo"`
	}
	for _, tc := range []struct {
		in  string
		val func() any
	}{
		{`{"X":"s"}`, func() any { return &S{X: 7} }}, // a type error
		{`{"x":1}`, func() any { return &F{X: 7} }},   // a format option (#104)
	} {
		val := tc.val()
		dst := val
		require.Error(t, jsoncolor.Unmarshal([]byte(tc.in), &dst), tc.in)
		require.Same(t, val, dst, tc.in)
		require.Equal(t, tc.val(), dst, tc.in)
	}

	// A nil pointer is still cleared, decoding null.
	var dst any = (*S)(nil)
	require.NoError(t, jsoncolor.Unmarshal([]byte(`null`), &dst))
	require.Nil(t, dst)
}

// TestParse_ArrayErrorConsumesArray checks that, when an element of a fixed
// array fails to decode, Parse returns the input after the array, as it
// does for a slice, a map and a struct.
func TestParse_ArrayErrorConsumesArray(t *testing.T) {
	type F struct {
		X int `json:"x,format:foo"`
	}
	for _, tc := range []struct {
		in string
		v  any
	}{
		{`[1,"x"] 123`, new([2]int)},
		{`["x",1,2] 123`, new([2]int)},
		{`[{},{}] 123`, new([2]F)},
		{`[1,"x"] 123`, new([]int)},
		{`{"a":"x","b":1} 123`, new(map[string]int)},
	} {
		rest, err := jsoncolor.Parse([]byte(tc.in), tc.v, 0)
		require.Error(t, err, tc.in)
		require.Equal(t, "123", string(rest), tc.in)
	}

	// A syntax error inside the array is still reported.
	_, err := jsoncolor.Parse([]byte(`[1,"x",] 123`), new([2]int), 0)
	var se *jsoncolor.SyntaxError
	require.ErrorAs(t, err, &se)
}
