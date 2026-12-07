package jsoncolor

import (
	"math"
	"math/bits"
	"math/rand/v2"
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
		// One parse per 64-fold growth, and one more for the byte that
		// completes the value or can't be valid.
		require.LessOrEqual(t, parses, bits.Len(uint(len(b)))/6+2, in[:10])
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
		require.Equal(t, uint8(stDone), s.state, in[:10])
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
	require.Equal(t, uint8(stDone), s.state)

	for k := range 40 {
		for _, bad := range []string{"\x01", "\x1f", `\q`, `\u12x`} {
			in := `"` + strings.Repeat("x", k) + bad
			s := valueScan{parsed: len(in)}
			require.True(t, s.scan([]byte(in)), "%q", in)
			require.True(t, s.bad, "%q", in)
		}
	}
}

// TestValueScan_MatchesParser checks valueScan against the parser on every
// prefix of random JSON, valid and corrupted, fed a byte at a time: the scan
// must find the value complete, or invalid, or needing more input, exactly
// when the parser does. readValue parses when the scan finds either of the
// first two, so that it returns on an open stream as soon as it can.
func TestValueScan_MatchesParser(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	for range 20000 {
		in := []byte(randJSON(rng, 3))
		if rng.IntN(2) == 0 {
			in = corrupt(rng, in)
		}
		if len(in) == 0 || isSpace(in[0]) {
			continue
		}
		var s valueScan
		for k := 1; k <= len(in); k++ {
			p := in[:k]
			s.scan(p)
			scanned := "more"
			switch {
			case s.bad:
				scanned = "invalid"
			case s.state == stDone:
				scanned = "complete"
			}

			v, r, err := parseValue(p)
			parsed := "complete"
			switch {
			case err != nil && len(r) == 0:
				parsed = "more"
			case err != nil:
				parsed = "invalid"
			case isNumberStart(v[0]) && len(r) == 0:
				parsed = "more" // the number may go on
			}
			if scanned != parsed {
				t.Fatalf("prefix %q of %q: scan says %s, parser says %s (err=%v, rest=%q)", p, in, scanned, parsed, err, r)
			}
		}
	}
}

// randJSON returns a random JSON value, nested at most depth deep, with
// random whitespace, escapes and number forms.
func randJSON(rng *rand.Rand, depth int) string {
	ws := func() string { return []string{"", "", " ", "\n\t", "\r "}[rng.IntN(5)] }
	n := rng.IntN(8)
	if depth == 0 {
		n = 3 + rng.IntN(5)
	}
	switch n {
	case 0, 1:
		var sb strings.Builder
		sb.WriteString("[" + ws())
		for i := range rng.IntN(4) {
			if i > 0 {
				sb.WriteString(ws() + "," + ws())
			}
			sb.WriteString(randJSON(rng, depth-1))
		}
		sb.WriteString(ws() + "]")
		return sb.String()
	case 2:
		var sb strings.Builder
		sb.WriteString("{" + ws())
		for i := range rng.IntN(4) {
			if i > 0 {
				sb.WriteString(ws() + "," + ws())
			}
			sb.WriteString(randString(rng) + ws() + ":" + ws() + randJSON(rng, depth-1))
		}
		sb.WriteString(ws() + "}")
		return sb.String()
	case 3, 4:
		return randString(rng)
	case 5:
		return []string{"true", "false", "null"}[rng.IntN(3)]
	default:
		return []string{"0", "-0", "12", "-3.25", "0.5e10", "1E-7", "6.02e+23", "-0.0", "123456789012345678901234567890"}[rng.IntN(9)]
	}
}

func randString(rng *rand.Rand) string {
	parts := []string{"a", "bc", "é", " ", `\"`, `\\`, `\/`, `\n`, `\t`, `\b`, `\f`, `\r`, `\u0041`, `\u00e9`, `\ud83d\ude00`, "xyzxyzxyz"}
	var sb strings.Builder
	sb.WriteByte('"')
	for range rng.IntN(6) {
		sb.WriteString(parts[rng.IntN(len(parts))])
	}
	sb.WriteByte('"')
	return sb.String()
}

// corrupt changes, inserts or deletes a few bytes of b at random.
func corrupt(rng *rand.Rand, b []byte) []byte {
	const set = "{}[]\":,.-+eE01aftnux\\ \x01\x7f\xff"
	b = append([]byte(nil), b...)
	for range 1 + rng.IntN(2) {
		if len(b) == 0 {
			break
		}
		i := rng.IntN(len(b))
		switch rng.IntN(3) {
		case 0:
			b[i] = set[rng.IntN(len(set))]
		case 1:
			b = append(b[:i], append([]byte{set[rng.IntN(len(set))]}, b[i:]...)...)
		default:
			b = append(b[:i], b[i+1:]...)
		}
	}
	return b
}

// TestValueScan_GrowthNoOverflow checks that the growth check doesn't
// overflow for a value parsed when it was already large, which on a 32-bit
// platform is one of 32 MiB, and would make readValue parse after every read.
func TestValueScan_GrowthNoOverflow(t *testing.T) {
	s := valueScan{parsed: math.MaxInt / 2}
	require.False(t, s.ready([]byte(`[`)))
}
