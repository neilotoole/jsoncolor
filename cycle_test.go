package jsoncolor_test

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

type cycNode struct{ Next *cycNode }

// TestMarshal_CycleValue verifies that a cyclic value fails with an
// *UnsupportedValueError whose Value is the pointer, map or slice found
// again, as in Go 1.27.5's encoding/json (#167), whatever encoding/json
// is built in: Go 1.27.0 to 1.27.4's default one leaves Value unset.
func TestMarshal_CycleValue(t *testing.T) {
	node := &cycNode{}
	node.Next = node
	m := map[string]any{}
	m["self"] = m
	s := make([]any, 1, 4)
	s[0] = s[:1:1] // a self-referential slice whose element has a smaller capacity

	tests := []struct {
		name string
		v    any
		want reflect.Value
	}{
		{"pointer", node, reflect.ValueOf(node)},
		{"map", m, reflect.ValueOf(m)},
		{"slice", s, reflect.ValueOf(s[:1:1])},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := jsoncolor.Marshal(tc.v)
			var uv *jsoncolor.UnsupportedValueError
			require.ErrorAs(t, err, &uv)
			require.Equal(t, "encountered a cycle via "+tc.want.Type().String(), uv.Str)
			require.True(t, uv.Value.IsValid(), "Value set")
			require.Equal(t, tc.want.Type(), uv.Value.Type())
			require.Equal(t, tc.want.UnsafePointer(), uv.Value.UnsafePointer())
			if tc.want.Kind() == reflect.Slice {
				require.Equal(t, tc.want.Len(), uv.Value.Len())
				require.Equal(t, tc.want.Cap(), uv.Value.Cap())
			}
		})
	}
}
