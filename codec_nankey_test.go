package jsoncolor_test

import (
	"bytes"
	"encoding"
	stdj "encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// nanKey is a float map key with MarshalText, as in #134's reproduction
// of item 11: NaN keys aren't equal to themselves.
type nanKey float64

func (k nanKey) MarshalText() ([]byte, error) {
	return fmt.Appendf(nil, "K:%v", float64(k)), nil
}

// nanStructKey is a struct map key with a float field, and MarshalText.
type nanStructKey struct{ F float64 }

func (k nanStructKey) MarshalText() ([]byte, error) {
	return fmt.Appendf(nil, "S:%v", k.F), nil
}

// encodeNaNMap encodes v with the given options.
func encodeNaNMap(t *testing.T, v any, sorted, colors, indent bool) string {
	t.Helper()
	var buf bytes.Buffer
	enc := jsoncolor.NewEncoder(&buf)
	enc.SetSortMapKeys(sorted)
	if colors {
		enc.SetColors(jsoncolor.DefaultColors())
	}
	if indent {
		enc.SetIndent("", "  ")
	}
	require.NoError(t, enc.Encode(v))
	return buf.String()
}

// TestMarshal_MapNaNKey checks that a map whose keys aren't equal to
// themselves, such as NaN floats behind MarshalText, is encoded with each
// key's value. v0.10.1 looked each value up by its key, which finds nothing
// for a NaN, and read a nil pointer (#134, item 11).
func TestMarshal_MapNaNKey(t *testing.T) {
	m := map[nanKey]string{nanKey(math.NaN()): "x", nanKey(math.NaN()): "y", 1: "b"}
	for _, sorted := range []bool{true, false} {
		for _, colors := range []bool{false, true} {
			for _, indent := range []bool{false, true} {
				got := encodeNaNMap(t, m, sorted, colors, indent)
				require.Equal(t, 2, strings.Count(got, `"K:NaN"`), got)
				for _, v := range []string{`"x"`, `"y"`, `"b"`} {
					require.Equal(t, 1, strings.Count(got, v), got)
				}
				if sorted && !colors {
					require.Less(t, strings.Index(got, `"K:1"`), strings.Index(got, `"K:NaN"`), got)
				}
			}
		}
	}

	// As encoding/json writes them.
	same := map[nanKey]string{nanKey(math.NaN()): "a", nanKey(math.NaN()): "a", 2: "c", 1: "b"}
	want, err := stdj.Marshal(same)
	require.NoError(t, err)
	got, err := jsoncolor.Marshal(same)
	require.NoError(t, err)
	require.Equal(t, `{"K:1":"b","K:2":"c","K:NaN":"a","K:NaN":"a"}`, string(want))
	require.Equal(t, string(want), string(got))

	// An interface key, and a struct key with a float field.
	ifc := map[encoding.TextMarshaler]int{nanKey(math.NaN()): 1, nanKey(math.NaN()): 2}
	got, err = jsoncolor.Marshal(ifc)
	require.NoError(t, err)
	require.Contains(t, []string{`{"K:NaN":1,"K:NaN":2}`, `{"K:NaN":2,"K:NaN":1}`}, string(got))
	st := map[nanStructKey]int{{F: math.NaN()}: 1, {F: 0.5}: 2}
	got, err = jsoncolor.Marshal(st)
	require.NoError(t, err)
	require.Equal(t, `{"S:0.5":2,"S:NaN":1}`, string(got))

	// Nested past the depth where cycle detection starts.
	const depth = 1100
	var deep any = m
	for range depth {
		deep = []any{deep}
	}
	got, err = jsoncolor.Marshal(deep)
	require.NoError(t, err)
	require.Equal(t, 2, strings.Count(string(got), `"K:NaN"`))
}

// TestMarshal_MapNaNKeyTypesUnchanged pins v0.10.1's output for maps whose
// keys may hold a NaN but don't, which now read their values with their
// keys, and for other text keys, which don't.
func TestMarshal_MapNaNKeyTypesUnchanged(t *testing.T) {
	m := map[nanKey]string{3: "c", 1: "a", 2: "b"}
	got, err := jsoncolor.Marshal(m)
	require.NoError(t, err)
	require.Equal(t, `{"K:1":"a","K:2":"b","K:3":"c"}`, string(got))
	require.Equal(t, "{\n  \"K:1\": \"a\",\n  \"K:2\": \"b\",\n  \"K:3\": \"c\"\n}\n", encodeNaNMap(t, m, true, false, true))
	unsorted := encodeNaNMap(t, m, false, false, false)
	for _, kv := range []string{`"K:1":"a"`, `"K:2":"b"`, `"K:3":"c"`} {
		require.Contains(t, unsorted, kv)
	}

	got, err = jsoncolor.Marshal(map[nanKey]string{})
	require.NoError(t, err)
	require.Equal(t, `{}`, string(got))
	got, err = jsoncolor.Marshal(map[nanKey]string(nil))
	require.NoError(t, err)
	require.Equal(t, `null`, string(got))

	got, err = jsoncolor.Marshal(map[nanKey]*int{1: nil})
	require.NoError(t, err)
	require.Equal(t, `{"K:1":null}`, string(got))
}
