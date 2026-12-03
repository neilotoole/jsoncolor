//go:build goexperiment.jsonv2

package jsoncolor_test

import (
	"bytes"
	stdjson "encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// dDeepJSON's MarshalJSON returns n nested arrays.
type dDeepJSON int

func (d dDeepJSON) MarshalJSON() ([]byte, error) {
	return []byte(strings.Repeat("[", int(d)) + strings.Repeat("]", int(d))), nil
}

// dNode and the named map and slice types below build cycles.
type (
	dNode struct {
		Name string
		Next *dNode
	}
	dMap   map[string]any
	dSlice []any
)

// nestedArrays returns v inside n arrays.
func nestedArrays(v any, n int) any {
	for i := 0; i < n; i++ {
		v = []any{v}
	}
	return v
}

// depthCases are values at and just past encoding/json's maximum nesting
// depth of 10000, and cyclic values, which it reports once the nesting
// passes 1000 rather than recursing without end.
func depthCases() []struct {
	name string
	v    any
} {
	node := &dNode{Name: "a"}
	node.Next = &dNode{Name: "b", Next: node}
	m := dMap{}
	m["self"] = m
	s := make(dSlice, 1)
	s[0] = s
	anyMap := map[string]any{"k": nil}
	anyMap["k"] = []any{anyMap}
	shared := &dNode{Name: "shared"}

	var deepPtr *dNode
	for i := 0; i < 10000; i++ {
		deepPtr = &dNode{Next: deepPtr}
	}

	return []struct {
		name string
		v    any
	}{
		{"arrays/max", nestedArrays(1, 10000)},
		{"arrays/over", nestedArrays(1, 10001)},
		{"arrays/over_in_object", map[string]any{"a": nestedArrays(1, 10000)}},
		{"arrays/over_after_member", struct {
			A string
			B any
		}{"<x>", nestedArrays(1, 9999)}},
		{"structs/over", deepPtr},
		{"MarshalJSON/max", dDeepJSON(10000)},
		{"MarshalJSON/over", dDeepJSON(10001)},
		{"MarshalJSON/over_nested", []dDeepJSON{10000}},
		{"MarshalJSON/over_in_object", map[string]any{"x": []any{1, dDeepJSON(9999)}}},
		{"RawMessage/over", stdjson.RawMessage(strings.Repeat("[", 10001) + strings.Repeat("]", 10001))},
		{"RawMessage/over_nested", []stdjson.RawMessage{stdjson.RawMessage(strings.Repeat("[", 10000) + strings.Repeat("]", 10000))}},
		{"cycle/pointer", node},
		{"cycle/pointer_nested", map[string]any{"x": []any{node}}},
		{"cycle/map", m},
		{"cycle/slice", s},
		{"cycle/any", anyMap},
		{"shared_not_cycle", []any{shared, shared, []*dNode{shared, shared}}},
	}
}

// TestMarshal_DepthMatchesStdlib verifies that values nested past the
// maximum depth, and cyclic values, fail as they do in encoding/json: the
// same error type and message, and for a *SyntaxError the same offset,
// through Marshal, MarshalIndent and a colored, indented Encoder.
func TestMarshal_DepthMatchesStdlib(t *testing.T) {
	for _, tc := range depthCases() {
		t.Run(tc.name, func(t *testing.T) {
			want, wantErr := stdjson.Marshal(tc.v)
			got, gotErr := jsoncolor.Marshal(tc.v)
			requireSameDepthResult(t, want, wantErr, got, gotErr)

			// Indented with a prefix only: indenting 10000 levels deep
			// would write hundreds of megabytes.
			want, wantErr = stdjson.MarshalIndent(tc.v, ">>", "")
			got, gotErr = jsoncolor.MarshalIndent(tc.v, ">>", "")
			requireSameDepthResult(t, want, wantErr, got, gotErr)

			want, wantErr = stdjson.MarshalIndent(tc.v, ">", "")
			var buf bytes.Buffer
			enc := jsoncolor.NewEncoder(&buf)
			enc.SetColors(jsoncolor.DefaultColors())
			enc.SetIndent(">", "")
			gotErr = enc.Encode(tc.v)
			got = bytes.TrimSuffix([]byte(methodANSI.ReplaceAllString(buf.String(), "")), []byte("\n"))
			requireSameDepthResult(t, want, wantErr, got, gotErr)
		})
	}
}

func requireSameDepthResult(t *testing.T, want []byte, wantErr error, got []byte, gotErr error) {
	t.Helper()
	requireSameResult(t, want, wantErr, got, gotErr)
	var wantSE, gotSE *stdjson.SyntaxError
	if errorsAs(wantErr, &wantSE) {
		require.True(t, errorsAs(gotErr, &gotSE), "got %T, want a *SyntaxError", gotErr)
		require.Equal(t, wantSE.Offset, gotSE.Offset)
	}
}

// TestEncode_DepthErrorResets verifies that an Encoder that fails on a
// value nested too deeply, or a cycle, encodes the next value correctly.
func TestEncode_DepthErrorResets(t *testing.T) {
	m := dMap{}
	m["self"] = m
	for _, bad := range []any{nestedArrays(1, 10001), m} {
		var buf bytes.Buffer
		enc := jsoncolor.NewEncoder(&buf)
		enc.SetIndent("", "  ")
		require.Error(t, enc.Encode(bad))
		buf.Reset()
		require.NoError(t, enc.Encode(map[string][]int{"a": {1}}))
		require.Equal(t, "{\n  \"a\": [\n    1\n  ]\n}\n", buf.String())
	}
}

// errorsAs is errors.As, for a target of a concrete pointer type.
func errorsAs[T error](err error, target *T) bool { return errors.As(err, target) }
