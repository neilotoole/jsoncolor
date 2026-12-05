//go:build goexperiment.jsonv2

package jsoncolor_test

import (
	"bytes"
	stdjson "encoding/json"
	"errors"
	"runtime"
	"runtime/debug"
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

// dRawJSON's MarshalJSON returns itself.
type dRawJSON string

func (d dRawJSON) MarshalJSON() ([]byte, error) { return []byte(d), nil }

// Types that refer to themselves other than through a struct.
type (
	dP *dP
	dS []dS
	dM map[string]dM
	dA [1]*dA
)

// pointerChain returns 1 behind n distinct pointers, each held by an any.
func pointerChain(n int) any {
	var v any = 1
	for range n {
		x := v
		v = &x
	}
	return v
}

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

	// Cycles through pointers and interfaces alone, which open no
	// containers: encoding/json reports them past depth 1000.
	var selfAny any
	selfAny = &selfAny
	var selfP dP
	selfP = &selfP
	var pingAny, pongAny any
	pingAny, pongAny = &pongAny, &pingAny

	// Output of a method or RawMessage that is too deep after whitespace or
	// HTML characters, which encoding/json counts as they are in it.
	deep := strings.Repeat("[", 9998) + "0" + strings.Repeat("]", 9998)
	var rawPrefixed []any
	for _, prefix := range []string{`{"a":"<","b":`, `{"a":"\u003c","b":`, "{\n \"a\"  :  \"<\", \"b\" : ", "  \n"} {
		suffix := "}"
		if !strings.HasPrefix(prefix, "{") {
			suffix = ""
		}
		rawPrefixed = append(rawPrefixed,
			nestedArrays(dRawJSON(prefix+deep+suffix), 3),
			nestedArrays(stdjson.RawMessage(prefix+deep+suffix), 3))
	}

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
		{"cycle/pointer_only_any", nestedArrays(selfAny, 1002)},
		{"cycle/pointer_only_named", nestedArrays(selfP, 1002)},
		{"cycle/pointer_only_mutual", nestedArrays(pingAny, 1500)},
		{"cycle/pointer_only_in_map", nestedArrays(map[string]any{"x": selfAny}, 1002)},
		{"pointer_chain_not_cycle", nestedArrays(pointerChain(5000), 1002)},
		{"empty/map", nestedArrays(map[string]int{}, 10000)},
		{"empty/map_any", nestedArrays(map[string]any{}, 10000)},
		{"empty/map_int_key", nestedArrays(map[int]int{}, 10000)},
		{"empty/slice", nestedArrays([]int{}, 10000)},
		{"empty/array", nestedArrays([0]int{}, 10000)},
		{"empty/struct", nestedArrays(struct{}{}, 10000)},
		{"raw/MarshalJSON_html", rawPrefixed[0]},
		{"raw/RawMessage_html", rawPrefixed[1]},
		{"raw/MarshalJSON_escaped", rawPrefixed[2]},
		{"raw/RawMessage_escaped", rawPrefixed[3]},
		{"raw/MarshalJSON_whitespace", rawPrefixed[4]},
		{"raw/RawMessage_whitespace", rawPrefixed[5]},
		{"raw/MarshalJSON_leading_whitespace", rawPrefixed[6]},
		{"raw/RawMessage_leading_whitespace", rawPrefixed[7]},
		// Invalid output, too deep before, or after, its syntax error;
		// invalid output can be too deep in fewer than two bytes a level.
		{"raw/MarshalJSON_deep_then_invalid", []any{dRawJSON(strings.Repeat("[", 10001) + "1 2")}},
		{"raw/MarshalJSON_short_deep_then_invalid", []any{dRawJSON(strings.Repeat("[", 10000) + "1 2")}},
		{"raw/MarshalJSON_unclosed_deep", map[string]any{"a": dRawJSON(strings.Repeat("[", 10000))}},
		{"raw/MarshalJSON_invalid_then_deep", []any{dRawJSON("[1 2," + strings.Repeat("[", 10001))}},
		{"raw/RawMessage_invalid_then_deep", []any{stdjson.RawMessage(`{"a" ` + strings.Repeat("[", 10001))}},
		// The bracket that would be too deep is itself invalid where it is.
		{"raw/MarshalJSON_invalid_at_deep_literal", dRawJSON(strings.Repeat("[", 10000) + "n[" + strings.Repeat("]", 10001))},
		{"raw/MarshalJSON_invalid_at_deep_number", dRawJSON(strings.Repeat("[", 10000) + "-[")},
		{"raw/MarshalJSON_invalid_at_deep_after_value", dRawJSON(strings.Repeat("[", 10000) + "1[")},
		{"raw/MarshalJSON_invalid_at_deep_name", dRawJSON(strings.Repeat("[", 9999) + "{[")},
		{"raw/MarshalJSON_invalid_at_deep_colon", dRawJSON(strings.Repeat("[", 9999) + `{"a"[`)},
		{"raw/MarshalJSON_invalid_at_deep_nested", []any{dRawJSON(strings.Repeat("[", 9998) + "[1[")}},
		{"raw/RawMessage_invalid_at_deep_nested", map[string]any{"a": stdjson.RawMessage(strings.Repeat("[", 9999) + "n[")}},
		{"raw/MarshalJSON_valid_at_deep_value", dRawJSON(strings.Repeat("[", 9999) + `{"a":[`)},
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

// TestMarshal_VeryDeepRawOutput verifies that MarshalJSON output and a
// RawMessage nested far past the maximum depth fail as in encoding/json
// rather than overflowing the stack while they are parsed, which once
// recursed once per level before the depth was checked. The stack is
// limited, so that the old code fails quickly.
func TestMarshal_VeryDeepRawOutput(t *testing.T) {
	defer debug.SetMaxStack(debug.SetMaxStack(64 << 20))
	const n = 1_000_000
	deep := strings.Repeat("[", n) + strings.Repeat("]", n)
	for _, v := range []any{dRawJSON(deep), []any{stdjson.RawMessage(deep)}} {
		want, wantErr := stdjson.Marshal(v)
		got, gotErr := jsoncolor.Marshal(v)
		requireSameResult(t, want, wantErr, got, gotErr)
	}
}

// TestMarshal_LargeArrayMapValues verifies that building the encoder for a
// map whose values are large arrays does not allocate an array, as it once
// did (twice) to learn whether the array type was pointer-shaped.
func TestMarshal_LargeArrayMapValues(t *testing.T) {
	type big struct {
		M map[string][1 << 28]byte
		P *[1 << 28]byte
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	got, err := jsoncolor.Marshal(big{})
	runtime.ReadMemStats(&after)
	require.NoError(t, err)
	require.Equal(t, `{"M":null,"P":null}`, string(got))
	require.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(64<<20))
}

// TestMarshal_RecursiveTypes verifies that types that refer to themselves
// other than through a struct (a named slice, map, array or pointer), which
// once overflowed the stack while their codec was built, encode and decode
// as in encoding/json.
func TestMarshal_RecursiveTypes(t *testing.T) {
	var p dP
	for _, v := range []any{
		dS{dS{}, nil},
		dM{"a": dM{"b": nil}},
		dA{},
		dA{&dA{}},
		dP(nil), &p,
		struct{ T dM }{dM{"x": {}}},
	} {
		want, wantErr := stdjson.Marshal(v)
		got, gotErr := jsoncolor.Marshal(v)
		requireSameResult(t, want, wantErr, got, gotErr)
	}

	for _, in := range []string{`[[],[[]],null]`, `{"a":{"b":{}},"c":null}`} {
		var wantS, gotS dS
		var wantM, gotM dM
		require.Equal(t, stdjson.Unmarshal([]byte(in), &wantS) == nil, jsoncolor.Unmarshal([]byte(in), &gotS) == nil)
		require.Equal(t, wantS, gotS)
		require.Equal(t, stdjson.Unmarshal([]byte(in), &wantM) == nil, jsoncolor.Unmarshal([]byte(in), &gotM) == nil)
		require.Equal(t, wantM, gotM)
	}
}

// TestMarshal_PointerShapedArrays verifies values whose type is an array of
// one pointer-shaped element, which an interface holds directly rather than
// by pointer, and which once crashed the encoder.
func TestMarshal_PointerShapedArrays(t *testing.T) {
	x := 7
	type onePtr struct{ P *int }
	for _, v := range []any{
		[1]*int{&x},
		[1]*int{},
		[1]onePtr{{&x}},
		[1][1]*int{{&x}},
		struct{ A [1]*int }{[1]*int{&x}},
		map[string][1]*int{"a": {&x}},
		[1]map[string]int{{"a": 1}},
		[]any{[1]*int{&x}},
	} {
		want, wantErr := stdjson.Marshal(v)
		got, gotErr := jsoncolor.Marshal(v)
		requireSameResult(t, want, wantErr, got, gotErr)

		var buf bytes.Buffer
		enc := jsoncolor.NewEncoder(&buf)
		enc.SetColors(jsoncolor.DefaultColors())
		require.NoError(t, enc.Encode(v))
		require.Equal(t, string(want)+"\n", methodANSI.ReplaceAllString(buf.String(), ""))
	}
}
