package jsoncolor_test

import (
	"bytes"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// repeatedErrorInput returns the input of Go 1.27.5's test for
// CVE-2026-97050 (TestUnmarshalRepeatedErrorAllocs), with n errors and a
// name of nameLen bytes: an object whose one member is an array of n
// numbers too large for a float64, each an error that doesn't stop the
// decoding, and then a 2.
func repeatedErrorInput(nameLen, n int) []byte {
	in := []byte(`{"`)
	in = append(in, bytes.Repeat([]byte("a"), nameLen)...)
	in = append(in, `":[`...)
	for range n {
		in = append(in, `1e999,`...)
	}
	return append(in, `2]}`...)
}

// unmarshalAllocBytes returns the bytes that decoding in, from
// repeatedErrorInput, into an any allocates. It requires the decoding to
// go on past the errors to the 2 at the end, and to return the error for
// the first element.
func unmarshalAllocBytes(t *testing.T, in []byte) uint64 {
	t.Helper()
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	var v any
	err := jsoncolor.Unmarshal(in, &v)
	runtime.ReadMemStats(&after)

	var te *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, err, &te)
	require.True(t, strings.HasSuffix(te.Field, ".0"), "error for the first element: %q", te.Field)
	m, _ := v.(map[string]any)
	require.Len(t, m, 1)
	for _, a := range m {
		arr, _ := a.([]any)
		require.NotEmpty(t, arr)
		require.Equal(t, 2.0, arr[len(arr)-1], "the element after the errors")
	}
	return after.TotalAlloc - before.TotalAlloc
}

// TestUnmarshal_RepeatedErrorAllocs verifies that an input of many errors
// that don't stop the decoding (#129) can't make the decoding allocate
// out of proportion to the input, as it could in Go 1.27.0 to 1.27.4's
// encoding/json (CVE-2026-97050), which built every error's full path:
// about 1 GB for this 62 KB input. Go 1.27.5 builds no path for an error
// after the first. In jsoncolor, each object and array keeps only the
// first error from its members, and gives only that one its part of the
// path, so the long name goes into one error's path. It still makes each
// error, at a fixed cost: here about 200 bytes an element, the element's
// own decoding included, in proportion to the input (#167).
func TestUnmarshal_RepeatedErrorAllocs(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector allocates more")
	}
	const name, n = 32 << 10, 5000

	// Build the decoder for an any first, which a test run on its own
	// would otherwise count.
	unmarshalAllocBytes(t, repeatedErrorInput(1, 1))

	in := repeatedErrorInput(name, n)
	got := unmarshalAllocBytes(t, in)
	require.Less(t, got, uint64(2<<20), "%d-byte input", len(in))

	// The long name is copied a few times, as the map key and in the first
	// error's path, not once for each error, which would be 160 MB.
	short := unmarshalAllocBytes(t, repeatedErrorInput(1, n))
	require.Less(t, got, short+16*name, "a %d-byte longer name", name)

	// Each error after the first costs the same, whatever the name and
	// however many errors there are.
	more := unmarshalAllocBytes(t, repeatedErrorInput(name, 2*n))
	require.Less(t, more, got+256*n, "256 bytes for each of %d more errors", n)
}
