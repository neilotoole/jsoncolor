package jsoncolor_test

import (
	"bytes"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// repeatedErrorInput returns the input of Go 1.27.5's test for
// CVE-2026-97050 (TestUnmarshalRepeatedErrorAllocs), with n elements and a
// name of nameLen bytes: an object whose one member is an array of n
// numbers too large for a float64, each an error that doesn't stop the
// decoding.
func repeatedErrorInput(nameLen, n int) []byte {
	in := []byte(`{"`)
	in = append(in, bytes.Repeat([]byte("a"), nameLen)...)
	in = append(in, `":[`...)
	for i := range n {
		if i > 0 {
			in = append(in, ',')
		}
		in = append(in, `1e999`...)
	}
	return append(in, `]}`...)
}

// unmarshalAllocBytes returns the bytes that decoding in into an any
// allocates, and requires the decoding to fail with an *UnmarshalTypeError.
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
	return after.TotalAlloc - before.TotalAlloc
}

// TestUnmarshal_RepeatedErrorAllocs verifies that an input of many errors
// that don't stop the decoding (#129) can't make the decoding allocate
// out of proportion to the input, as it could in Go 1.27.0 to 1.27.4's
// encoding/json (CVE-2026-97050), which built each error's path: about
// 1 GB for this 62 KB input. Go 1.27.5 builds no error after the first.
// jsoncolor never builds the path of an error after the first, which is
// the error it returns. It still makes each error, at a fixed cost: here
// about 180 bytes an element, the element's own decoding included, so
// what it allocates stays in proportion to the input (#167).
func TestUnmarshal_RepeatedErrorAllocs(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector allocates more")
	}
	const name, n = 32 << 10, 5000
	in := repeatedErrorInput(name, n)
	got := unmarshalAllocBytes(t, in)
	require.Less(t, got, uint64(2<<20), "%d-byte input", len(in))

	// The long name is copied a few times, as the map key and in the first
	// error's path, not once for each error, which would be 160 MB.
	short := unmarshalAllocBytes(t, repeatedErrorInput(1, n))
	require.Less(t, got-short, uint64(16*name), "a %d-byte longer name", name)

	// Each error after the first costs the same, whatever the name and
	// however many errors there are.
	more := unmarshalAllocBytes(t, repeatedErrorInput(name, 2*n))
	require.Less(t, (more-got)/n, uint64(256), "bytes per error")
}
