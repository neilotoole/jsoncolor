package jsoncolor_test

import (
	"fmt"
	"runtime"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// TestUnmarshal_EmbedFallbackRawNotObject verifies that decoding into a
// RawMessage catch-all field whose content does not end with a closing
// brace fails, rather than panicking as Go 1.27.4's encoding/json does.
func TestUnmarshal_EmbedFallbackRawNotObject(t *testing.T) {
	type R struct {
		R jsoncolor.RawMessage `json:",embed"`
	}
	for _, raw := range []string{`[1]`, ` `, `{"z":0`} {
		v := R{jsoncolor.RawMessage(raw)}
		err := jsoncolor.Unmarshal([]byte(`{"a":1}`), &v)
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, err, &te, "%q", raw)
	}
}

// TestUnmarshal_EmbedFallbackUnexportedNilPointer verifies that a member
// for a catch-all field promoted through a nil pointer to an unexported
// embedded struct fails, as any field there does, rather than panicking as
// Go 1.27.4's encoding/json does: with an *UnmarshalTypeError, after which
// the rest of the object is decoded (#129).
func TestUnmarshal_EmbedFallbackUnexportedNilPointer(t *testing.T) {
	type inner struct {
		M map[string]int `json:",embed"`
	}
	type outer struct {
		X int
		*inner
	}
	var v outer
	err := jsoncolor.Unmarshal([]byte(`{"k":2,"X":1}`), &v)
	require.ErrorContains(t, err, "cannot set embedded pointer to unexported struct")
	var te *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, err, &te)
	require.Equal(t, 1, v.X)
	require.Nil(t, v.inner)
}

// TestUnmarshal_EmbedFallbackRawLinear verifies that decoding many members
// into a RawMessage catch-all allocates in proportion to the input, not to
// the square of the number of members, as it did when each member copied
// the members before it.
func TestUnmarshal_EmbedFallbackRawLinear(t *testing.T) {
	type R struct {
		R jsoncolor.RawMessage `json:",embed"`
	}
	in := []byte{'{'}
	for i := range 8000 {
		if i > 0 {
			in = append(in, ',')
		}
		in = strconv.AppendQuote(in, fmt.Sprintf("k%06d", i))
		in = append(in, ':', '1')
	}
	in = append(in, '}')

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	var v R
	require.NoError(t, jsoncolor.Unmarshal(in, &v))
	runtime.ReadMemStats(&after)
	require.Equal(t, string(in), string(v.R))
	require.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(20*len(in)))
}

// TestMarshal_EmbedFallbackMapAllocs checks that encoding a map catch-all
// field allocates no more per member than encoding the map on its own.
func TestMarshal_EmbedFallbackMapAllocs(t *testing.T) {
	type E struct{ N int }
	type R struct {
		M map[string]E `json:",embed"`
	}
	const n = 1000
	r := R{M: make(map[string]E, n)}
	for i := range n {
		r.M["k"+strconv.Itoa(i)] = E{N: i}
	}
	allocs := func(v any) float64 {
		return testing.AllocsPerRun(10, func() {
			if _, err := jsoncolor.Marshal(v); err != nil {
				t.Fatal(err)
			}
		})
	}
	require.LessOrEqual(t, allocs(r), allocs(r.M)+5)
}
