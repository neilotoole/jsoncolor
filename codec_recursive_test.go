package jsoncolor_test

import (
	stdjson "encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// Named slice, array, map and pointer types that refer to themselves. The
// first use of each overflowed the stack in v0.10.1, as building its codec
// recursed without end.
type (
	recTree    map[string]recTree
	recList    []recList
	recPtr     *recPtr
	recArrList [2][]recArrList
	recMapList map[string][]recMapList
	recListMap []map[string]recListMap
	recStruct  struct {
		T recTree
		L recList
	}
)

// TestRecursiveTypes checks that self-referential named types encode and
// decode as with encoding/json, nested in each other and in structs.
func TestRecursiveTypes(t *testing.T) {
	testCases := []struct {
		name string
		in   string
		new  func() any
	}{
		{"tree", `{"a":{"b":{},"c":null}}`, func() any { return new(recTree) }},
		{"list", `[[],[[]],null,[[[]]]]`, func() any { return new(recList) }},
		{"ptr", `null`, func() any { return new(recPtr) }},
		{"array-list", `[[[[],[]]],null]`, func() any { return new(recArrList) }},
		{"map-list", `{"a":[{"b":[]},{}],"c":null}`, func() any { return new(recMapList) }},
		{"list-map", `[{"a":[{"b":[]}]},{}]`, func() any { return new(recListMap) }},
		{"struct", `{"T":{"a":{}},"L":[[],[[]]]}`, func() any { return new(recStruct) }},
		{"slice-of-tree", `[{"a":{}},null]`, func() any { return new([]recTree) }},
		{"map-of-list", `{"a":[[]]}`, func() any { return new(map[string]recList) }},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, want := tc.new(), tc.new()
			require.NoError(t, jsoncolor.Unmarshal([]byte(tc.in), got))
			require.NoError(t, stdjson.Unmarshal([]byte(tc.in), want))
			require.Equal(t, want, got)

			b, err := jsoncolor.Marshal(got)
			require.NoError(t, err)
			wantB, err := stdjson.Marshal(want)
			require.NoError(t, err)
			require.Equal(t, string(wantB), string(b))

			// Through a pointer, and in an interface.
			b, err = jsoncolor.Marshal(&got)
			require.NoError(t, err)
			require.Equal(t, string(wantB), string(b))
			var v any = got
			b, err = jsoncolor.MarshalIndent(v, "", "  ")
			require.NoError(t, err)
			wantB, err = stdjson.MarshalIndent(v, "", "  ")
			require.NoError(t, err)
			require.Equal(t, string(wantB), string(b))
		})
	}

	// A pointer to a pointer of the same type.
	var nilPtr recPtr
	b, err := jsoncolor.Marshal(recPtr(&nilPtr))
	require.NoError(t, err)
	require.Equal(t, "null", string(b))

	// Errors deep within a recursive type keep their path.
	var ute *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(`{"a":{"b":1}}`), new(recTree)), &ute)
	require.Equal(t, "a.b.", ute.Field)
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(`[[],[1]]`), new(recList)), &ute)
	require.Equal(t, "1.0.", ute.Field)

	// The depth limit applies to them.
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(deepArrays(maxDecodeDepth+1)), new(recList)),
		deepArrays(maxDecodeDepth + 1)[maxDecodeDepth:])
	require.NoError(t, jsoncolor.Unmarshal([]byte(deepArrays(maxDecodeDepth)), new(recList)))
	in := strings.Repeat(`{"a":`, 3_000_000)
	requireMaxDepthError(t, jsoncolor.Unmarshal([]byte(in), new(recTree)), in[len(`{"a":`)*maxDecodeDepth:])
}
