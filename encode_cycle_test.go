package jsoncolor_test

import (
	"bytes"
	stdjson "encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

type (
	cycleNode struct {
		Next *cycleNode
		N    int
	}
	cycleHolder struct {
		M map[string]any
		S []any
	}
	cycleSlice []cycleSlice
)

// cycleValues returns values that contain themselves, by name.
func cycleValues() map[string]any {
	m := map[string]any{"a": 1}
	m["self"] = m

	n := &cycleNode{N: 1}
	n.Next = n

	s := make([]any, 2)
	s[0], s[1] = 1, s

	var a any
	a = &a

	h := &cycleHolder{M: map[string]any{}}
	h.S = []any{h}
	h.M["h"] = h

	// A map, a slice and a map in turn.
	m2 := map[string]any{}
	m2["s"] = []any{map[string]any{"m": m2}}

	rs := make(cycleSlice, 1)
	rs[0] = rs

	typed := map[string]map[string]any{"a": {}}
	typed["a"]["back"] = typed

	// A map whose key type may hold a NaN, which has its own encoder.
	nan := map[nanKey]any{1: nil}
	nan[1] = nan

	return map[string]any{
		"map": m, "pointer": n, "slice": s, "any-pointer": &a, "struct": h,
		"map-slice-map": m2, "recursive-slice": rs, "typed-map": typed,
		"in-slice": []any{1, m}, "in-struct": struct{ X any }{X: n},
		"nan-key-map": nan,
	}
}

// TestMarshal_Cycle checks that a value that contains itself fails to
// encode with encoding/json's error, as of Go 1.26, rather than recursing
// without end: v0.10.1 overflowed the stack, which ends the process.
func TestMarshal_Cycle(t *testing.T) {
	for name, v := range cycleValues() {
		t.Run(name, func(t *testing.T) {
			_, want := stdjson.Marshal(v)
			require.Error(t, want)

			_, err := jsoncolor.Marshal(v)
			var uve *jsoncolor.UnsupportedValueError
			require.ErrorAs(t, err, &uve)
			require.Equal(t, want.Error(), err.Error())
			var stdUVE *stdjson.UnsupportedValueError
			require.ErrorAs(t, want, &stdUVE)
			require.Equal(t, stdUVE.Value.Type(), uve.Value.Type())

			_, err = jsoncolor.MarshalIndent(v, "", "  ")
			require.EqualError(t, err, want.Error())

			// The colored path, with indentation, through an Encoder that
			// then encodes another value as before.
			var buf bytes.Buffer
			enc := jsoncolor.NewEncoder(&buf)
			enc.SetColors(jsoncolor.DefaultColors())
			enc.SetIndent("", "  ")
			require.EqualError(t, enc.Encode(v), want.Error())
			require.Zero(t, buf.Len())
			require.NoError(t, enc.Encode([]int{1}))
			require.Equal(t, "[\n  1\n]\n", ansiRe.ReplaceAllString(buf.String(), ""))
		})
	}
}

// TestMarshal_DeepWithoutCycle checks that a value nested deeply without a
// cycle encodes as before, as with encoding/json before Go 1.27, past the
// depth at which pointers, maps and slices are tracked.
func TestMarshal_DeepWithoutCycle(t *testing.T) {
	var list *cycleNode
	for i := range 20_000 {
		list = &cycleNode{Next: list, N: i}
	}
	var nested any = 1
	for range 3_000 {
		nested = map[string]any{"a": []any{nested}}
	}
	// The same map, twice, side by side and so not a cycle.
	shared := map[string]any{"x": 1}
	var sides any = []any{shared, shared}
	for range 1_500 {
		sides = []any{sides, shared}
	}

	for _, v := range []any{list, nested, sides} {
		want, err := stdjson.Marshal(v)
		require.NoError(t, err)
		got, err := jsoncolor.Marshal(v)
		require.NoError(t, err)
		require.Equal(t, string(want), string(got))
	}
}

// TestMarshalIndent_DeepWithoutCycle checks that indentation is unchanged
// past the depth at which pointers, maps and slices are tracked, where the
// encoder carries them on its own copy of the Indenter, colored or not.
func TestMarshalIndent_DeepWithoutCycle(t *testing.T) {
	var v any = []any{1, "x"}
	for i := range 1_200 {
		v = map[string]any{"a": []any{v, i}, "b": i}
	}
	want, err := stdjson.MarshalIndent(v, "> ", "  ")
	require.NoError(t, err)
	got, err := jsoncolor.MarshalIndent(v, "> ", "  ")
	require.NoError(t, err)
	require.Equal(t, string(want), string(got))

	var buf bytes.Buffer
	enc := jsoncolor.NewEncoder(&buf)
	enc.SetColors(jsoncolor.DefaultColors())
	enc.SetIndent("> ", "  ")
	require.NoError(t, enc.Encode(v))
	require.NoError(t, enc.Encode(v)) // the Encoder's Indenter is as it was
	require.Equal(t, string(want)+"\n"+string(want)+"\n", ansiRe.ReplaceAllString(buf.String(), ""))
}

// TestIndenter_Comparable checks that Indenter values can still be
// compared and used as map keys, as in v0.10.1, though the encoder's own
// copies of an Indenter carry the set of what it is inside of.
func TestIndenter_Comparable(t *testing.T) {
	a, b := *jsoncolor.NewIndenter("", "  "), *jsoncolor.NewIndenter("", "  ")
	require.True(t, a == b)
	m := map[jsoncolor.Indenter]int{a: 1}
	require.Equal(t, 1, m[b])
}

// TestAppend_InternalFlags checks that Append ignores flags a caller sets in
// the bits that hold the encoder's own state.
func TestAppend_InternalFlags(t *testing.T) {
	v := map[string]any{"a": []any{1, map[string]any{"b": 2}}}
	want, err := jsoncolor.Append(nil, v, jsoncolor.EscapeHTML|jsoncolor.SortMapKeys, nil, nil)
	require.NoError(t, err)
	for _, flags := range []jsoncolor.AppendFlags{1 << 16, 1000 << 16, (1<<11 - 1) << 16} {
		got, err := jsoncolor.Append(nil, v, jsoncolor.EscapeHTML|jsoncolor.SortMapKeys|flags, nil, nil)
		require.NoError(t, err, "flags %#x", flags)
		require.Equal(t, string(want), string(got), "flags %#x", flags)
	}
}
