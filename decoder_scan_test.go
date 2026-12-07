package jsoncolor

import (
	"math/bits"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestValueScan_ParsesBounded checks that a Decoder reading a large value a
// byte at a time parses it only a few times, rather than after every read,
// which made decoding quadratic (#114).
func TestValueScan_ParsesBounded(t *testing.T) {
	for _, in := range []string{
		`[` + strings.Repeat(`{"a":"x\"]}","b":[1,true,null]},`, 5000) + `0]`,
		`"` + strings.Repeat(`ab\"\\`, 20000) + `"`,
		// Invalid, with a byte that can't be valid early on.
		`[1 x` + strings.Repeat(` 2`, 50000),
		// A number has no fixed length.
		strings.Repeat("7", 100000) + ".5e+3",
	} {
		b := []byte(in)
		var s valueScan
		parses := 0
		for i := 1; i <= len(b); i++ {
			if s.ready(b[:i]) {
				parses++
			}
		}
		// One parse per fourfold growth, one more for the first byte that
		// may complete the value or can't be valid, and for a number, one
		// for each of its first 64 bytes.
		limit := bits.Len(uint(len(b)))/2 + 2
		if isNumberStart(b[0]) {
			limit += maxEagerNumber
		}
		require.LessOrEqual(t, parses, limit, in[:10])
	}
}

// TestValueScan_Complete checks that the scan finds where a value may end,
// so that readValue parses it then.
func TestValueScan_Complete(t *testing.T) {
	for _, in := range []string{`{}`, `[[],{"]":"}"}]`, `"a\"b"`, `"\\"`, `["a\nb"]`, `"\u00e9\/"`, `{"a":["\\\""]}`} {
		var s valueScan
		s.parsed = len(in) // as if parsed just now, so only the scan counts
		require.True(t, s.scan([]byte(in)), in)

		s = valueScan{}
		require.False(t, s.scan([]byte(in[:len(in)-1])), in)
	}
}

// TestValueScan_ValidJSON checks that scanning valid JSON a byte at a time
// never finds a byte that can't be valid, and finds that the value may be
// complete at its last byte, with every string and container closed.
func TestValueScan_ValidJSON(t *testing.T) {
	if codeJSON == nil {
		codeInit()
	}
	ins := []string{
		string(codeJSON),
		`"` + strings.Repeat(`\"\\\/\b\f\n\r\t\u00e9é😀`, 100) + `"`,
		`{"a\\":["\\\\",{"\"":[]},"\\\""],"b":[true,false,null,-0.5e-3,1E+2]}`,
		`["a\nb","c\td",{"e\/f":"g\u0041h"},"\"x"]`,
	}
	for _, in := range ins {
		b := []byte(in)
		var s valueScan
		for i := 1; i < len(b); i++ {
			s.scan(b[:i])
		}
		require.True(t, s.scan(b), in[:10])
		require.False(t, s.bad, in[:10])
		require.False(t, s.str, in[:10])
		require.Zero(t, s.depth, in[:10])
	}
}

// TestValueScan_StringAlignment checks the scan of a string eight bytes at
// a time: a quote, an escape or a control character at any offset is found.
func TestValueScan_StringAlignment(t *testing.T) {
	var sb strings.Builder
	sb.WriteString(`"`)
	for k := range 40 {
		for _, esc := range []string{`\"`, `\\`, `\n`, `\u00e9`, "é"} {
			sb.WriteString(strings.Repeat("x", k))
			sb.WriteString(esc)
		}
	}
	sb.WriteString(`"`)
	in := sb.String()
	var s valueScan
	s.parsed = len(in)
	require.True(t, s.scan([]byte(in)))
	require.False(t, s.bad)
	require.False(t, s.str)

	for k := range 40 {
		for _, bad := range []string{"\x01", "\x1f", `\q`, `\u12x`} {
			in := `"` + strings.Repeat("x", k) + bad
			s := valueScan{parsed: len(in)}
			require.True(t, s.scan([]byte(in)), "%q", in)
			require.True(t, s.bad, "%q", in)
		}
	}
}
