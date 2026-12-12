package jsoncolor_test

import (
	stdjson "encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// TestMarshal_PointerShapedArray checks that values of an array type of one
// pointer-shaped element, which an interface holds as the value itself,
// encode as with encoding/json. v0.10.1 read such a value as its own
// address, and panicked with a nil pointer dereference, or read invalid
// memory.
func TestMarshal_PointerShapedArray(t *testing.T) {
	x, y := 1, "s"
	type oneArray struct{ A [1]*int }
	for _, v := range []any{
		[1]*int{&x},
		[1]*int{nil},
		[1][1]*int{{&x}},
		[1]map[string]int{{"a": 1}},
		[1]*string{&y},
		oneArray{A: [1]*int{&x}},
		map[string][1]*int{"a": {&x}, "b": {nil}},
		[]any{[1]*int{&x}, oneArray{}},
		map[string]any{"a": [1]*int{&x}},
		// Values that were already handled, which must not change.
		&x,
		map[string]int{"a": 1},
		struct{ P *int }{P: &x},
		[1]int{1},
		[2]*int{&x, nil},
	} {
		want, err := stdjson.Marshal(v)
		require.NoError(t, err)
		got, err := jsoncolor.Marshal(v)
		require.NoError(t, err)
		require.Equal(t, string(want), string(got), "%T", v)
	}
}
