package jsoncolor

import (
	"bytes"
	stdjson "encoding/json"
	"encoding/json/jsontext"
	"io"
	"math"
	"math/bits"
	mathrand "math/rand"
	"math/rand/v2"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neilotoole/jsoncolor/colors"
	"github.com/segmentio/encoding/json"
	"github.com/stretchr/testify/require"
)

func TestEquivalenceStdlibCode(t *testing.T) {
	if codeJSON == nil {
		codeInit()
	}

	bufStdj := &bytes.Buffer{}
	err := stdjson.NewEncoder(bufStdj).Encode(codeStruct)
	require.NoError(t, err)

	bufSegmentj := &bytes.Buffer{}
	err = json.NewEncoder(bufSegmentj).Encode(codeStruct)
	require.NoError(t, err)
	require.Equal(t, bufStdj.String(), bufSegmentj.String())

	bufJ := &bytes.Buffer{}
	err = NewEncoder(bufJ).Encode(codeStruct)
	require.Equal(t, bufStdj.String(), bufJ.String())
}

// Types for parityExtraValues.
type parityInner struct {
	X int    `json:",omitempty"`
	Y string `json:",omitempty"`
}

type parityNilEmbedOnly struct{ *parityInner }

type parityNilEmbedMiddle struct {
	A int
	*parityInner
	C int
}

type parityNilEmbedLast struct {
	A int
	C int
	*parityInner
}

type parityAllOmitEmpty struct {
	A int    `json:",omitempty"`
	B string `json:",omitempty"`
}

type parityFuncField struct{ F func() }

// parityExtraValues supplements the vendored testValues with shapes that
// exercise nil embedded struct pointers, omitempty through embedded pointers, empty
// indented structs, and encode errors, on both the fast and slow paths.
var parityExtraValues = []interface{}{
	parityNilEmbedOnly{},
	parityNilEmbedMiddle{A: 1, C: 2},
	parityNilEmbedLast{A: 1, C: 2},
	parityNilEmbedMiddle{A: 1, parityInner: &parityInner{}, C: 2},
	parityNilEmbedMiddle{A: 1, parityInner: &parityInner{X: 5, Y: "y"}, C: 2},
	parityAllOmitEmpty{},
	struct{ In parityAllOmitEmpty }{},
	parityFuncField{},
	[]func(){nil},
	map[string]func(){"a": nil},
	[]interface{}{1, parityFuncField{}},
}

// slowColors is an empty, non-nil palette. The encoder takes the fast
// paths only when clrs is nil, so passing slowColors routes the same
// colorless encode through the general walk; since every Color is empty,
// no ANSI escapes are written and the output must be byte-identical.
var slowColors = &Palette{}

// TestEncode_FastPathParity asserts that the colorless fast paths
// produce byte-identical output to the general (slow) walk for every
// value in testValues. Append takes the fast path when clrs is nil;
// slowColors forces the general walk. Neither side emits color. The two
// outputs must be equal, otherwise the fast path has diverged.
//
// SortMapKeys is included in every config because map iteration is
// otherwise nondeterministic across the two calls — without sorting,
// fast and slow would see different orderings of the same map and
// diverge harmlessly.
func TestEncode_FastPathParity(t *testing.T) {
	prefix, indent2 := "", "  "
	tab := "\t"
	configs := []struct {
		name    string
		flags   AppendFlags
		prefix  string
		indent  string
		indentr bool
	}{
		{name: "flat", flags: SortMapKeys},
		{name: "flat_escapeHTML", flags: EscapeHTML | SortMapKeys},
		{name: "indent_2sp", flags: SortMapKeys, indentr: true, prefix: prefix, indent: indent2},
		{name: "indent_2sp_escapeHTML", flags: EscapeHTML | SortMapKeys, indentr: true, prefix: prefix, indent: indent2},
		{name: "indent_tab", flags: SortMapKeys, indentr: true, prefix: prefix, indent: tab},
		{name: "indent_with_prefix", flags: SortMapKeys, indentr: true, prefix: ">>", indent: indent2},
		{name: "indent_disabled", flags: SortMapKeys, indentr: true, prefix: "", indent: ""},
	}

	for _, cfg := range configs {
		t.Run(cfg.name, func(t *testing.T) {
			for _, v := range append(testValues[:], parityExtraValues...) {
				t.Run(testName(v), func(t *testing.T) {
					// Each call uses its own Indenter clone because the
					// Indenter carries per-encode depth state.
					var fastIndentr, slowIndentr *Indenter
					if cfg.indentr {
						fastIndentr = NewIndenter(cfg.prefix, cfg.indent)
						slowIndentr = NewIndenter(cfg.prefix, cfg.indent)
					}

					fast, fastErr := Append(nil, v, cfg.flags, nil, fastIndentr)
					slow, slowErr := Append(nil, v, cfg.flags, slowColors, slowIndentr)

					if (fastErr == nil) != (slowErr == nil) {
						t.Fatalf("error mismatch: fast=%v slow=%v", fastErr, slowErr)
					}
					if fastErr != nil {
						if fastErr.Error() != slowErr.Error() {
							t.Fatalf("error text mismatch: fast=%v slow=%v", fastErr, slowErr)
						}
						if !bytes.Equal(fast, slow) {
							t.Fatalf("error-path byte mismatch: fast=%q slow=%q", fast, slow)
						}
						return
					}

					if !bytes.Equal(fast, slow) {
						t.Errorf("fast/slow byte mismatch")
						t.Logf("fast (%d bytes): %q", len(fast), string(fast))
						t.Logf("slow (%d bytes): %q", len(slow), string(slow))
					}
				})
			}
		})
	}
}

// benchMixedRecord is a typed value used by BenchmarkFastVsSlow to
// isolate fast-path savings from interface boxing and buffer growth.
type benchMixedRecord struct {
	I   int
	I64 int64
	F32 float32
	F64 float64
	S   string
	B1  bool
	B2  bool
	T   time.Time
}

// BenchmarkFastVsSlow compares the colorless fast path against the
// general (slow) walk on identical data, with the output buffer pre-sized so
// growth is not measured. The only variable is whether the fast path is
// taken: fast=Append with nil colors, slow=Append with slowColors. Any
// nonzero delta is the fast path's contribution.
func BenchmarkFastVsSlow(b *testing.B) {
	rec := benchMixedRecord{
		I: 1, I64: 2, F32: 2.71, F64: 3.14,
		S: "hello world", B1: true, B2: false,
		T: time.Unix(1631659220, 0),
	}

	cases := []struct {
		name   string
		indent bool
	}{
		{name: "flat"},
		{name: "indent", indent: true},
	}

	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			var indentr *Indenter
			if tc.indent {
				indentr = NewIndenter("", "  ")
			}
			buf := make([]byte, 0, 4096)

			b.Run("fast", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					buf, _ = Append(buf[:0], rec, EscapeHTML|SortMapKeys, nil, indentr)
				}
			})
			b.Run("slow", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					buf, _ = Append(buf[:0], rec, EscapeHTML|SortMapKeys, slowColors, indentr)
				}
			})
		})
	}
}

// TestEncode_UnsortedMapErrorRollsBack verifies that when an element of a
// map fails to encode with SortMapKeys unset, both the fast and slow paths
// roll the buffer back to its length on entry, matching the sorted branches
// and every other container. Single-key maps keep iteration deterministic.
func TestEncode_UnsortedMapErrorRollsBack(t *testing.T) {
	values := []interface{}{
		map[string]RawMessage{"a": RawMessage(`{bad`)},
		map[string]interface{}{"a": func() {}},
		map[string]int{"a": 1, "b": 2}, // control: must succeed on both paths
	}

	for _, indentr := range []*Indenter{nil, NewIndenter("", "  ")} {
		for _, v := range values {
			name := testName(v)
			if indentr != nil {
				name += "/indent"
			}
			t.Run(name, func(t *testing.T) {
				prefix := []byte("prefix")

				fast, fastErr := Append(append([]byte(nil), prefix...), v, 0, nil, indentr)
				slow, slowErr := Append(append([]byte(nil), prefix...), v, 0, slowColors, indentr)

				if (fastErr == nil) != (slowErr == nil) {
					t.Fatalf("error mismatch: fast=%v slow=%v", fastErr, slowErr)
				}
				if fastErr == nil {
					return
				}
				if fastErr.Error() != slowErr.Error() {
					t.Fatalf("error text mismatch: fast=%v slow=%v", fastErr, slowErr)
				}
				if string(fast) != string(prefix) {
					t.Errorf("fast path did not roll back: %q", fast)
				}
				if string(slow) != string(prefix) {
					t.Errorf("slow path did not roll back: %q", slow)
				}
			})
		}
	}
}

// marshalIndentExtraValues supplements testValues and parityExtraValues
// with the shapes where an inline indenter and a post-hoc re-indent are
// most likely to disagree: empty containers, which must stay on one line,
// and RawMessage payloads with irregular internal whitespace, which the
// post-hoc pass normalizes and the inline pass must normalize identically.
var marshalIndentExtraValues = []interface{}{
	map[string]int{},
	[]int{},
	[]interface{}{},
	map[string]interface{}{"e": map[string]int{}, "l": []int{}},
	[]interface{}{map[string]int{}, []int{}, []interface{}{[]int{}}},
	struct {
		E map[string]int `json:"e"`
		L []int          `json:"l"`
	}{E: map[string]int{}, L: []int{}},
	RawMessage(`{}`),
	RawMessage(`[]`),
	RawMessage(`{"x":  [1,2 ,{"y" :null}],"z" : {} , "w":[ ]}`),
	struct {
		A int        `json:"a"`
		R RawMessage `json:"r"`
	}{A: 1, R: RawMessage(`{"x": [1,2,{"y":null}], "z":{}}`)},
	[]RawMessage{RawMessage(`1`), RawMessage(`{"a":{"b":[]}}`)},
	map[string]RawMessage{"k": RawMessage(`[{"a":1},{"b":2}]`)},
}

// TestMarshalIndent_Parity asserts that MarshalIndent produces exactly
// the bytes of the two-pass algorithm it replaced: Marshal followed by
// Indent. That algorithm is kept here as the oracle rather than relied on
// in the implementation, so the test pins the contract regardless of how
// MarshalIndent is built.
//
// The ("", "") config is the one that matters most. encoding/json.Indent
// still breaks lines when both prefix and indent are empty, so
// MarshalIndent(v, "", "") is not compact output, unlike
// Encoder.SetIndent("", ""), which disables indentation.
//
// Where jsoncolor.Marshal agrees with encoding/json.Marshal byte-for-byte,
// the output is additionally checked against encoding/json.MarshalIndent.
func TestMarshalIndent_Parity(t *testing.T) {
	configs := []struct {
		name           string
		prefix, indent string
	}{
		{name: "2sp", prefix: "", indent: "  "},
		{name: "tab", prefix: "", indent: "\t"},
		{name: "prefix_2sp", prefix: "> ", indent: "  "},
		{name: "prefix_only", prefix: "> ", indent: ""},
		{name: "both_empty", prefix: "", indent: ""},
		{name: "odd", prefix: "\t\t", indent: "x"},
	}

	values := append(append(testValues[:], parityExtraValues...), marshalIndentExtraValues...)

	for _, cfg := range configs {
		t.Run(cfg.name, func(t *testing.T) {
			for _, v := range values {
				t.Run(testName(v), func(t *testing.T) {
					// Oracle: the two-pass algorithm.
					var want []byte
					compact, wantErr := Marshal(v)
					if wantErr == nil {
						tmp := &bytes.Buffer{}
						if wantErr = Indent(tmp, compact, cfg.prefix, cfg.indent); wantErr == nil {
							want = tmp.Bytes()
						}
					}

					got, gotErr := MarshalIndent(v, cfg.prefix, cfg.indent)

					if (wantErr == nil) != (gotErr == nil) {
						t.Fatalf("error mismatch: want=%v got=%v", wantErr, gotErr)
					}
					if wantErr != nil {
						if wantErr.Error() != gotErr.Error() {
							t.Fatalf("error text mismatch: want=%v got=%v", wantErr, gotErr)
						}
						if got != nil {
							t.Fatalf("expected nil bytes on error, got %q", got)
						}
						return
					}

					if !bytes.Equal(want, got) {
						t.Errorf("byte mismatch against Marshal+Indent")
						t.Logf("want (%d bytes): %q", len(want), string(want))
						t.Logf("got  (%d bytes): %q", len(got), string(got))
					}

					// Cross-check against the standard library where the
					// compact forms already agree.
					stdCompact, stdErr := stdjson.Marshal(v)
					if stdErr != nil || !bytes.Equal(stdCompact, compact) {
						return
					}
					std, stdErr := stdjson.MarshalIndent(v, cfg.prefix, cfg.indent)
					if stdErr != nil {
						t.Fatalf("stdlib MarshalIndent: %v", stdErr)
					}
					if !bytes.Equal(std, got) {
						t.Errorf("byte mismatch against encoding/json.MarshalIndent")
						t.Logf("std (%d bytes): %q", len(std), string(std))
						t.Logf("got (%d bytes): %q", len(got), string(got))
					}
				})
			}
		})
	}
}

// Based on https://github.com/segmentio/encoding/blob/v0.1.14/ascii/valid_test.go
var testCases = [...]struct {
	valid      bool
	validPrint bool
	str        string
}{
	{valid: true, validPrint: true, str: ""},
	{valid: true, validPrint: true, str: "hello"},
	{valid: true, validPrint: true, str: "Hello World!"},
	{valid: true, validPrint: true, str: "Hello\"World!"},
	{valid: true, validPrint: true, str: "Hello\\World!"},
	{valid: true, validPrint: false, str: "Hello\nWorld!"},
	{valid: true, validPrint: false, str: "Hello\rWorld!"},
	{valid: true, validPrint: false, str: "Hello\tWorld!"},
	{valid: true, validPrint: false, str: "Hello\bWorld!"},
	{valid: true, validPrint: false, str: "Hello\fWorld!"},
	{valid: true, validPrint: true, str: "H~llo World!"},
	{valid: true, validPrint: true, str: "H~llo"},
	{valid: false, validPrint: false, str: "你好"},
	{valid: true, validPrint: true, str: "~"},
	{valid: false, validPrint: false, str: "\x80"},
	{valid: true, validPrint: false, str: "\x7F"},
	{valid: false, validPrint: false, str: "\xFF"},
	{valid: true, validPrint: true, str: "some kind of long string with only ascii characters."},
	{valid: false, validPrint: false, str: "some kind of long string with a non-ascii character at the end.\xff"},
	{valid: true, validPrint: true, str: strings.Repeat("1234567890", 1000)},
}

func TestAsciiValid(t *testing.T) {
	for _, tc := range testCases {
		t.Run(limit(tc.str), func(t *testing.T) {
			expect := tc.validPrint

			if valid := asciiValidPrint([]byte(tc.str)); expect != valid {
				t.Errorf("expected %t but got %t", expect, valid)
			}
		})
	}
}

func TestAsciiValidPrint(t *testing.T) {
	for _, tc := range testCases {
		t.Run(limit(tc.str), func(t *testing.T) {
			expect := tc.validPrint

			if valid := asciiValidPrint([]byte(tc.str)); expect != valid {
				t.Errorf("expected %t but got %t", expect, valid)
			}
		})
	}
}

func limit(s string) string {
	if len(s) > 17 {
		return s[:17] + "..."
	}
	return s
}

// TestAppendInt verifies that appendInt and appendUint produce exactly what
// strconv produces, across small values, every power of ten and its
// neighbours, the extremes of both types, and random values.
func TestAppendInt(t *testing.T) {
	var ints []int64
	var uints []uint64

	for i := int64(-1100); i <= 1100; i++ {
		ints = append(ints, i)
	}
	for i := uint64(0); i <= 1100; i++ {
		uints = append(uints, i)
	}
	p := uint64(1)
	for range 20 {
		for _, d := range []int64{-1, 0, 1} {
			uints = append(uints, p+uint64(d))
			ints = append(ints, int64(p)+d, -int64(p)+d)
		}
		p *= 10
	}
	ints = append(ints, math.MinInt64, math.MinInt64+1, math.MaxInt64, math.MaxInt64-1)
	uints = append(uints, math.MaxUint64, math.MaxUint64-1, math.MaxInt64, math.MaxInt64+1)

	rng := mathrand.New(mathrand.NewSource(1))
	for range 10000 {
		ints = append(ints, rng.Int63()>>uint(rng.Intn(63)), -(rng.Int63() >> uint(rng.Intn(63))))
		uints = append(uints, rng.Uint64()>>uint(rng.Intn(64)))
	}

	prefix := []byte("x")
	for _, n := range ints {
		want := strconv.AppendInt(prefix, n, 10)
		got := appendInt(prefix, n)
		if string(want) != string(got) {
			t.Fatalf("appendInt(%d) = %q, want %q", n, got, want)
		}
	}
	for _, u := range uints {
		want := strconv.AppendUint(prefix, u, 10)
		got := appendUint(prefix, u)
		if string(want) != string(got) {
			t.Fatalf("appendUint(%d) = %q, want %q", u, got, want)
		}
	}
}

// TestAppendEscapeLineTerminators checks that U+2028 and U+2029 are
// escaped wherever they are in the input, and that other bytes, including
// an 0xE2 that doesn't start either, are kept.
func TestAppendEscapeLineTerminators(t *testing.T) {
	for in, want := range map[string]string{
		"":                     "",
		"abc":                  "abc",
		"\u2028":               `\u2028`,
		"a\u2029":              `a\u2029`,
		"\u2028\u2029\u2028":   `\u2028\u2029\u2028`,
		"x\u2027\u202a\u20acy": "x\u2027\u202a\u20acy",
		"\xe2":                 "\xe2",
		"a\xe2":                "a\xe2",
		"\xe2\x80":             "\xe2\x80",
		"\xe2\u2028":           "\xe2\\u2028",
		"\xe2\xe2\x80\xa9z":    "\xe2\\u2029z",
	} {
		got := appendEscapeLineTerminators([]byte("pre"), []byte(in))
		require.Equal(t, "pre"+want, string(got), "%q", in)
	}
}

// TestParseDecimal checks that parseDecimal accepts exactly an optional
// '-' and 1 to 19 decimal digits, giving strconv.ParseUint's value for the
// digits, on chosen and random input.
func TestParseDecimal(t *testing.T) {
	inputs := []string{
		"", "-", "+", "0", "-0", "00", "007", "-007", "+7", "1_0", " 1", "1 ", "0x1",
		"123456789012345678", "-123456789012345678", "999999999999999999",
		"1234567890123456789", "9223372036854775807", "-9223372036854775808",
		"0000000000000000001", "9999999999999999999", "-9999999999999999999",
		"18446744073709551615", "00000000000000000001", "١",
	}
	const alphabet = "0123456789012345678901234567890123456789-+ _x"
	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // test input
	for range 100000 {
		b := make([]byte, r.IntN(21))
		for i := range b {
			b[i] = alphabet[r.IntN(len(alphabet))]
		}
		inputs = append(inputs, string(b))
	}

	simple := regexp.MustCompile(`^-?[0-9]{1,19}$`)
	for _, s := range inputs {
		n, neg, ok := parseDecimal(s)
		require.Equal(t, simple.MatchString(s), ok, "%q", s)
		if ok {
			digits, isNeg := strings.CutPrefix(s, "-")
			require.Equal(t, isNeg, neg, "%q", s)
			want, err := strconv.ParseUint(digits, 10, 64)
			require.NoError(t, err, "%q", s)
			require.Equal(t, want, n, "%q", s)
		}
	}
}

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

// BenchmarkDecoderToken reads codeJSON with Decoder.Token (#135): every token
// of it, compact and indented, the indented whitespace being what the
// Decoder skips between tokens (#144); and, as code that streams a large
// array does, an array of its nodes with Token for the brackets, More, and
// Decode for each element.
func BenchmarkDecoderToken(b *testing.B) {
	if codeJSON == nil {
		codeInit()
	}
	var indented bytes.Buffer
	if err := Indent(&indented, codeJSON, "", "  "); err != nil {
		b.Fatal(err)
	}
	for _, in := range []struct {
		name string
		data []byte
	}{
		{"compact", codeJSON},
		{"indented", indented.Bytes()},
	} {
		b.Run(in.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(in.data)))
			for b.Loop() {
				dec := NewDecoder(bytes.NewReader(in.data))
				for {
					_, err := dec.Token()
					if err == io.EOF {
						break
					}
					if err != nil {
						b.Fatal(err)
					}
				}
			}
		})
	}

	b.Run("elements", func(b *testing.B) {
		// The corpus's nodes, without their kids, as one array.
		var nodes []codeNode
		var walk func(n *codeNode)
		walk = func(n *codeNode) {
			nodes = append(nodes, codeNode{
				Name: n.Name, CLWeight: n.CLWeight, Touches: n.Touches,
				MinT: n.MinT, MaxT: n.MaxT, MeanT: n.MeanT,
			})
			for _, k := range n.Kids {
				walk(k)
			}
		}
		walk(codeStruct.Tree)
		data, err := stdjson.MarshalIndent(nodes, "", "  ")
		if err != nil {
			b.Fatal(err)
		}

		b.ReportAllocs()
		b.SetBytes(int64(len(data)))
		for b.Loop() {
			dec := NewDecoder(bytes.NewReader(data))
			if _, err := dec.Token(); err != nil {
				b.Fatal(err)
			}
			for dec.More() {
				var n codeNode
				if err := dec.Decode(&n); err != nil {
					b.Fatal(err)
				}
			}
			if _, err := dec.Token(); err != nil {
				b.Fatal(err)
			}
		}
	})
}

type token struct {
	delim Delim
	value RawValue
	err   error
	depth int
	index int
	isKey bool
}

func delim(s string, depth, index int) token {
	return token{
		delim: Delim(s[0]),
		value: RawValue(s),
		depth: depth,
		index: index,
	}
}

func key(v string, depth, index int) token {
	return token{
		value: RawValue(v),
		depth: depth,
		index: index,
		isKey: true,
	}
}

func value(v string, depth, index int) token {
	return token{
		value: RawValue(v),
		depth: depth,
		index: index,
	}
}

func tokenize(b []byte) (tokens []token) {
	t := NewTokenizer(b)

	for t.Next() {
		tokens = append(tokens, token{
			delim: t.Delim,
			value: t.Value,
			err:   t.Err,
			depth: t.Depth,
			index: t.Index,
			isKey: t.IsKey,
		})
	}

	if t.Err != nil {
		panic(t.Err)
	}

	return tokens
}

func TestTokenizer(t *testing.T) {
	tests := []struct {
		input  []byte
		tokens []token
	}{
		{
			input: []byte(`null`),
			tokens: []token{
				value(`null`, 0, 0),
			},
		},

		{
			input: []byte(`true`),
			tokens: []token{
				value(`true`, 0, 0),
			},
		},

		{
			input: []byte(`false`),
			tokens: []token{
				value(`false`, 0, 0),
			},
		},

		{
			input: []byte(`""`),
			tokens: []token{
				value(`""`, 0, 0),
			},
		},

		{
			input: []byte(`"Hello World!"`),
			tokens: []token{
				value(`"Hello World!"`, 0, 0),
			},
		},

		{
			input: []byte(`-0.1234`),
			tokens: []token{
				value(`-0.1234`, 0, 0),
			},
		},

		{
			input: []byte(` { } `),
			tokens: []token{
				delim(`{`, 0, 0),
				delim(`}`, 0, 0),
			},
		},

		{
			input: []byte(`{ "answer": 42 }`),
			tokens: []token{
				delim(`{`, 0, 0),
				key(`"answer"`, 1, 0),
				delim(`:`, 1, 0),
				value(`42`, 1, 0),
				delim(`}`, 0, 0),
			},
		},

		{
			input: []byte(`{ "sub": { "key-A": 1, "key-B": 2, "key-C": 3 } }`),
			tokens: []token{
				delim(`{`, 0, 0),
				key(`"sub"`, 1, 0),
				delim(`:`, 1, 0),
				delim(`{`, 1, 0),
				key(`"key-A"`, 2, 0),
				delim(`:`, 2, 0),
				value(`1`, 2, 0),
				delim(`,`, 2, 0),
				key(`"key-B"`, 2, 1),
				delim(`:`, 2, 1),
				value(`2`, 2, 1),
				delim(`,`, 2, 1),
				key(`"key-C"`, 2, 2),
				delim(`:`, 2, 2),
				value(`3`, 2, 2),
				delim(`}`, 1, 0),
				delim(`}`, 0, 0),
			},
		},

		{
			input: []byte(` [ ] `),
			tokens: []token{
				delim(`[`, 0, 0),
				delim(`]`, 0, 0),
			},
		},

		{
			input: []byte(`[1, 2, 3]`),
			tokens: []token{
				delim(`[`, 0, 0),
				value(`1`, 1, 0),
				delim(`,`, 1, 0),
				value(`2`, 1, 1),
				delim(`,`, 1, 1),
				value(`3`, 1, 2),
				delim(`]`, 0, 0),
			},
		},
	}

	for _, test := range tests {
		t.Run(string(test.input), func(t *testing.T) {
			tokens := tokenize(test.input)

			if !reflect.DeepEqual(tokens, test.tokens) {
				t.Error("tokens mismatch")
				t.Logf("expected: %+v", test.tokens)
				t.Logf("found:    %+v", tokens)
			}
		})
	}
}

// TestTokenizer_IsKey checks which tokens are object keys against jsontext, on
// random input, which has empty objects and arrays in every position.
func TestTokenizer_IsKey(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		in := []byte(randJSON(rng, 4))

		var want []bool
		dec := jsontext.NewDecoder(bytes.NewReader(in), jsontext.AllowDuplicateNames(true))
		for {
			tok, err := dec.ReadToken()
			if err == io.EOF {
				break
			}
			require.NoError(t, err, "%s", in)
			switch tok.Kind() {
			case '{', '}', '[', ']':
				continue
			}
			// The count is of names and values, so it's odd after a name.
			kind, n := dec.StackIndex(dec.StackDepth())
			want = append(want, kind == '{' && n%2 == 1)
		}

		var got []bool
		for _, tok := range tokenize(in) {
			if tok.delim == 0 {
				got = append(got, tok.isKey)
			}
		}
		require.Equal(t, want, got, "%s", in)
	}
}

// TestTokenizer_Unbalanced checks that a comma outside a container, and a
// closing bracket that doesn't match the open one, are errors.
func TestTokenizer_Unbalanced(t *testing.T) {
	for _, in := range []string{`,`, `{},1`, `1,2`, `}`, `]`, `{}}`, `[1}`, `{"a":1]`} {
		t.Run(in, func(t *testing.T) {
			tok := NewTokenizer([]byte(in))
			for tok.Next() {
			}
			require.Error(t, tok.Err)
			require.False(t, tok.Next())

			tok.Reset([]byte(`[1]`))
			require.True(t, tok.Next())
			require.NoError(t, tok.Err)
		})
	}
}

func BenchmarkTokenizer(b *testing.B) {
	values := []struct {
		scenario string
		payload  []byte
	}{
		{
			scenario: "null",
			payload:  []byte(`null`),
		},

		{
			scenario: "true",
			payload:  []byte(`true`),
		},

		{
			scenario: "false",
			payload:  []byte(`false`),
		},

		{
			scenario: "number",
			payload:  []byte(`-1.23456789`),
		},

		{
			scenario: "string",
			payload:  []byte(`"1234567890"`),
		},

		{
			scenario: "object",
			payload: []byte(`{
    "timestamp": "2019-01-09T18:59:57.456Z",
    "channel": "server",
    "type": "track",
    "event": "Test",
    "userId": "test-user-whatever",
    "messageId": "test-message-whatever",
    "integrations": {
        "whatever": {
            "debugMode": false
        },
        "myIntegration": {
            "debugMode": true
        }
    },
    "properties": {
        "trait1": 1,
        "trait2": "test",
        "trait3": true
    },
    "settings": {
        "apiKey": "1234567890",
        "debugMode": false,
        "directChannels": [
            "server",
            "client"
        ],
        "endpoint": "https://somewhere.com/v1/integrations/segment"
    }
}`),
		},
	}

	benchmarks := []struct {
		scenario string
		function func(*testing.B, []byte)
	}{
		{
			scenario: "github.com/segmentio/encoding/json",
			function: func(b *testing.B, json []byte) {
				t := NewTokenizer(nil)

				for i := 0; i < b.N; i++ {
					t.Reset(json)

					for t.Next() {
						// Does nothing other than iterating over each token to measure the
						// CPU and memory footprint.
					}

					if t.Err != nil {
						b.Error(t.Err)
					}
				}
			},
		},
	}

	for _, bechmark := range benchmarks {
		b.Run(bechmark.scenario, func(b *testing.B) {
			for _, value := range values {
				b.Run(value.scenario, func(b *testing.B) {
					bechmark.function(b, value.payload)
				})
			}
		})
	}
}

func TestParseString(t *testing.T) {
	tests := []struct {
		in  string
		out string
		ext string
	}{
		{`""`, `""`, ``},
		{`"1234567890"`, `"1234567890"`, ``},
		{`"Hello World!"`, `"Hello World!"`, ``},
		{`"Hello\"World!"`, `"Hello\"World!"`, ``},
		{`"\\"`, `"\\"`, ``},
	}

	for _, test := range tests {
		t.Run(test.in, func(t *testing.T) {
			out, ext, err := parseString([]byte(test.in))
			if err != nil {
				t.Errorf("%s => %s", test.in, err)
				return
			}

			if s := string(out); s != test.out {
				t.Error("invalid output")
				t.Logf("expected: %s", test.out)
				t.Logf("found:    %s", s)
			}

			if s := string(ext); s != test.ext {
				t.Error("invalid extra bytes")
				t.Logf("expected: %s", test.ext)
				t.Logf("found:    %s", s)
			}
		})
	}
}

// TestAppendFoldedName verifies that two names fold to the same bytes
// exactly when strings.EqualFold reports them equal.
func TestAppendFoldedName(t *testing.T) {
	tests := []string{
		"",
		"A",
		"a",
		"__segment_internal",
		"someFieldWithALongBName",
		"Hello World!",
		"Hello\"World!",
		"Hello\\World!",
		"Hello\nWorld!",
		"Hello\rWorld!",
		"Hello\tWorld!",
		"Hello\bWorld!",
		"Hello\fWorld!",
		"你好",
		"<",
		">",
		"&",
		"\u001944",
		"\u00c2e>",
		"\u00c2V?",
		"\u000e=8",
		"\u001944\u00c2e>\u00c2V?\u000e=8",
		"ir\u001bQJ\u007f\u0007y\u0015)",
		"s", "S", "\u017f", "k", "K", "\u212a", "\u00e9s", "\u00c9S", "\u00c9\u017f", "a_b", "a-b", "ab",
		"\u03a3", "\u03c3", "\u03c2", "\xff", "\ufffd", "\u0130", "i", "I", "\u0131",
	}

	for _, x := range tests {
		for _, y := range tests {
			for _, y := range []string{y, strings.ToUpper(y), strings.ToLower(y)} {
				fx := string(appendFoldedName(nil, []byte(x)))
				fy := string(appendFoldedName(nil, []byte(y)))
				if (fx == fy) != strings.EqualFold(x, y) {
					t.Errorf("%q and %q fold to %q and %q, but EqualFold reports %v", x, y, fx, fy, strings.EqualFold(x, y))
				}
			}
		}
	}
}

func BenchmarkParseString(b *testing.B) {
	s := []byte(`"__segment_internal"`)

	for i := 0; i != b.N; i++ {
		parseString(s)
	}
}

func BenchmarkToLower(b *testing.B) {
	s := []byte("someFieldWithALongName")

	for i := 0; i != b.N; i++ {
		bytes.ToLower(s)
	}
}

func BenchmarkAppendFoldedName(b *testing.B) {
	a := []byte(nil)
	s := []byte("someFieldWithALongName")

	for i := 0; i != b.N; i++ {
		a = appendFoldedName(a[:0], s)
	}
}

var (
	benchmarkHasPrefixString = []byte("some random string")
	benchmarkHasPrefixResult = false
)

func BenchmarkHasPrefix(b *testing.B) {
	for i := 0; i < b.N; i++ {
		benchmarkHasPrefixResult = hasPrefix(benchmarkHasPrefixString, "null")
	}
}

func BenchmarkHasNullPrefix(b *testing.B) {
	for i := 0; i < b.N; i++ {
		benchmarkHasPrefixResult = hasNullPrefix(benchmarkHasPrefixString)
	}
}

func BenchmarkHasTruePrefix(b *testing.B) {
	for i := 0; i < b.N; i++ {
		benchmarkHasPrefixResult = hasTruePrefix(benchmarkHasPrefixString)
	}
}

func BenchmarkHasFalsePrefix(b *testing.B) {
	for i := 0; i < b.N; i++ {
		benchmarkHasPrefixResult = hasFalsePrefix(benchmarkHasPrefixString)
	}
}

func BenchmarkParseStringEscapeNone(b *testing.B) {
	j := []byte(`"` + strings.Repeat(`a`, 1000) + `"`)
	var s string
	b.SetBytes(int64(len(j)))

	for i := 0; i < b.N; i++ {
		if err := Unmarshal(j, &s); err != nil {
			b.Fatal(err)
		}
		s = ""
	}
}

func BenchmarkParseStringEscapeOne(b *testing.B) {
	j := []byte(`"` + strings.Repeat(`a`, 998) + `\n"`)
	var s string
	b.SetBytes(int64(len(j)))

	for i := 0; i < b.N; i++ {
		if err := Unmarshal(j, &s); err != nil {
			b.Fatal(err)
		}
		s = ""
	}
}

func BenchmarkParseStringEscapeAll(b *testing.B) {
	j := []byte(`"` + strings.Repeat(`\`, 1000) + `"`)
	var s string
	b.SetBytes(int64(len(j)))

	for i := 0; i < b.N; i++ {
		if err := Unmarshal(j, &s); err != nil {
			b.Fatal(err)
		}
		s = ""
	}
}

// TestColorMarks checks that colorMarks has the prefix and suffix of every
// field of Palette.
func TestColorMarks(t *testing.T) {
	clrs := new(Palette)
	v := reflect.ValueOf(clrs).Elem()
	var want []string
	for i := range v.NumField() {
		if !v.Type().Field(i).IsExported() {
			continue // the embedded json/v2 Options
		}
		name := v.Type().Field(i).Name
		v.Field(i).Set(reflect.ValueOf(colors.Raw("<"+name, name+">")))
		want = append(want, "<"+name, name+">")
	}
	require.ElementsMatch(t, want, colorMarks(clrs))
	require.Empty(t, colorMarks(nil))
	require.Empty(t, colorMarks(new(Palette)))
}

// TestPuncMarks checks that colorsPunc is true if the palette sets any one of
// the fields that color punctuation, and false if it sets only others, and
// that each mark from puncMarks.use has the colors of its palette, not those
// of an earlier one.
func TestPuncMarks(t *testing.T) {
	marks := new(puncMarks)
	require.False(t, colorsPunc(nil))
	require.False(t, colorsPunc(new(Palette)))
	require.False(t, colorsPunc(DefaultPalette()))

	c, long := colors.Raw("<", ">"), colors.Raw("<<<<", "")
	require.False(t, colorsPunc(&Palette{
		Null: c, Bool: c, Number: c, String: c, Key: c, Bytes: c, Time: c, TextMarshaler: c,
	}))

	for _, test := range []struct {
		clrs *Palette
		want string
	}{
		{&Palette{Punc: c}, "<[><]><{><}><,><:>"},
		{&Palette{Punc: long}, "<<<<[<<<<]<<<<{<<<<}<<<<,<<<<:"},
		{&Palette{Brackets: c}, "<[><]>{},:"},
		{&Palette{Braces: c}, "[]<{><}>,:"},
		{&Palette{Comma: c}, "[]{}<,>:"},
		{&Palette{Colon: c}, "[]{},<:>"},
		{&Palette{Punc: c, Comma: long}, "<[><]><{><}><<<<,<:>"},
	} {
		require.True(t, colorsPunc(test.clrs))
		m := marks.use(test.clrs)
		var got []byte
		for _, v := range []byte("[]{},:") {
			got = appendPunc(got, m, v)
		}
		require.Equal(t, test.want, string(got))
	}

	// Each field's change counts, though the rest stay as they were.
	clrs := &Palette{Punc: c, Brackets: c, Braces: c, Comma: c, Colon: c}
	for i, field := range []*Color{&clrs.Punc, &clrs.Brackets, &clrs.Braces, &clrs.Comma, &clrs.Colon} {
		// The first three share their strings' memory, but not their lengths.
		text := "<<<<"
		for _, clr := range []Color{
			colors.Raw(text, text), colors.Raw(text[:1], text), colors.Raw(text[:1], text[:1]),
			colors.Raw(text[:1], ">"), {}, c,
		} {
			*field = clr
			fresh := new(puncMarks)
			require.Equal(t, fresh.use(clrs).marks, marks.use(clrs).marks, "field %d, %q", i, clr)
		}
	}

	// A color's text may be in memory that is used again, as that of a string
	// decoded with DontCopyString is, once its input is no longer needed.
	src, prefix, suffix := []byte(`"A"`), new(puncMarks), new(puncMarks)
	for _, v := range []string{"A", "B"} {
		copy(src[1:], v)
		var text string
		_, err := Parse(src, &text, DontCopyString)
		require.NoError(t, err)
		m := prefix.use(&Palette{Punc: colors.Raw(text, "")})
		require.Equal(t, v+",", string(appendPunc(nil, m, ',')))
		m = suffix.use(&Palette{Punc: colors.Raw("<", text)})
		require.Equal(t, "<,"+v, string(appendPunc(nil, m, ',')))
	}
}

// TestPuncMarks_Reused checks that marks aren't made again for a palette
// with the same colors, which is what makes them worth keeping.
func TestPuncMarks_Reused(t *testing.T) {
	palette := func() *Palette {
		return &Palette{Punc: colors.Raw(strings.Clone("<"), strings.Clone(">")), Colon: colors.Raw("(", "")}
	}
	marks := new(puncMarks)
	require.Equal(t, "<,>", string(appendPunc(nil, marks.use(palette()), ',')))
	marks.marks[puncIndex(',')][1] = '!' // Making the marks again would undo this.
	require.Equal(t, "<!>", string(appendPunc(nil, marks.use(palette()), ',')))
}
