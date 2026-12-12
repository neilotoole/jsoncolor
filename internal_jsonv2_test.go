//go:build goexperiment.jsonv2

package jsoncolor

import (
	"bytes"
	stdjson "encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// compactError reproduces Go 1.27's default encoding/json Compact errors,
// so these tests compare the two, which needs the jsonv2 experiment.

// syntaxInputs are valid and invalid JSON texts covering each error
// compactError reports.
var syntaxInputs = []string{
	``, ` `, "\t\r\n", `null`, `true`, `false`, `0`, `-0`, `1.5e+10`, `""`, `{}`, `[]`,
	`{"a":[1,{"b":null}],"c":"d"}`, ` [ 1 , 2 ] `, `{"a":1,"a":2}`,
	`[ 1 2 ]`, `[1}`, `[1,]`, `[,1]`, `[`, `[1`, `[1,`, `[ `,
	`{"a" 1}`, `{"a":1,}`, `{"a":1 "b":2}`, `{1:2}`, `{`, `{"a"`, `{"a":`, `{"a":1`, `{"a":1,`,
	`{"a":}`, `{,}`, `{"a"}`, `{]`, `[}`, `}`, `]`, `:`, `,`,
	`tru`, `nul`, `fals`, `t`, `trUe`, `nulll`, `True`, `nil`, `n x`,
	`"abc`, `"`, `"\`, `"\x"`, `"\q"`, `"\u"`, `"\u12"`, `"\u12x"`, `"\u12x4"`, `"\uZZZZ"`,
	`"\ud800"`, `"\ud800\u0041"`, `"\u00e9"`, `"\/\b\f\n\r\t\"\\"`, "\"\x01\"", "\"\x7f\"",
	"\"\xff\"", "\"\xe2\x82\"", "\"\xe2\x82", "\"\xe2", "\"é\"", "\"\\é\"", "\"\\\xff\"",
	"\"\xef\xbf\xbd\"", "\"\\u12\xff\"", "\"<>&\"", "\"\u2028\"",
	`-`, `--1`, `-a`, `01`, `00`, `1.`, `1.a`, `.5`, `1e`, `1e+`, `1e-`, `1ea`, `1E5`, `+1`,
	`1x`, `[1x]`, `{"a":1x}`, `0x10`, `1 2`, `"a" "b"`, `{} {}`, `[] x`, `null,`,
	"\u00e9", "\xff", "\x00", "`", "[\xff]", "{\"a\":\xff}", "[\u00e9]", "[1 \u00e9]",
	"\ufeff1", "\u00a01", "[1,\u2028]",
	strings.Repeat("[", 10000) + strings.Repeat("]", 10000),
	strings.Repeat("[", 10001) + strings.Repeat("]", 10001),
	strings.Repeat(`{"a":`, 10001) + "1" + strings.Repeat("}", 10001),
	strings.Repeat("[", 10002) + "x",
}

func requireCompactErrorMatches(t *testing.T, src []byte) {
	t.Helper()
	want := stdjson.Compact(new(bytes.Buffer), src)
	got := compactError(src)
	if (want == nil) != (got == nil) {
		t.Fatalf("compactError(%q) = %v, encoding/json: %v", src, got, want)
	}
	if want == nil {
		return
	}
	var ws, gs *SyntaxError
	if !errors.As(want, &ws) || !errors.As(got, &gs) {
		t.Fatalf("compactError(%q) = %T %v, encoding/json: %T %v", src, got, got, want, want)
	}
	if gs.Error() != ws.Error() || gs.Offset != ws.Offset {
		t.Fatalf("compactError(%q) = %q at %d, encoding/json: %q at %d",
			src, gs.Error(), gs.Offset, ws.Error(), ws.Offset)
	}
}

// TestCompactError_MatchesStdlib compares compactError to encoding/json's
// Compact on syntaxInputs and on random mutations of them.
func TestCompactError_MatchesStdlib(t *testing.T) {
	for _, s := range syntaxInputs {
		requireCompactErrorMatches(t, []byte(s))
	}

	// Mutate the shorter inputs: insert, delete or replace bytes drawn from
	// JSON's syntax and some that are invalid in it.
	const alphabet = "{}[]:,\" \t\n\\/u0123456789abcdefABCDEF.eE+-ntrlsx\x00\x01\x7f\x80\xbf\xc3\xe2\xef\xff"
	rng := rand.New(rand.NewPCG(1, 2))
	for range 200000 {
		s := []byte(syntaxInputs[rng.IntN(len(syntaxInputs))])
		if len(s) > 64 {
			continue
		}
		for range 1 + rng.IntN(3) {
			c := alphabet[rng.IntN(len(alphabet))]
			switch i := rng.IntN(len(s) + 1); {
			case rng.IntN(3) == 0 && i < len(s):
				s = append(s[:i], s[i+1:]...)
			case rng.IntN(2) == 0 && i < len(s):
				s[i] = c
			default:
				s = append(s[:i], append([]byte{c}, s[i:]...)...)
			}
		}
		requireCompactErrorMatches(t, s)
	}
}

func FuzzCompactError(f *testing.F) {
	for _, s := range syntaxInputs {
		if len(s) < 1000 {
			f.Add([]byte(s))
		}
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		requireCompactErrorMatches(t, src)
	})
}

// TestJSONTextIOErrorType checks that jsontextIOErrorType is the type of
// jsontext's error for one from a reader, which methodStopError matches
// to stop the decoding as encoding/json does: it's unexported, so a probe
// finds it, and a change to jsontext would go unnoticed otherwise.
func TestJSONTextIOErrorType(t *testing.T) {
	if got := jsontextIOErrorType.String(); got != "*jsontext.ioError" {
		t.Fatalf("jsontextIOErrorType is %s, want *jsontext.ioError", got)
	}
}

// stdlibJSONv2 reports whether encoding/json is backed by json/v2, as in
// Go 1.27's default build. With GOEXPERIMENT=nojsonv2 it is the older
// implementation, which some tests' expectations differ from (#98).
const stdlibJSONv2 = true

// TestUnmarshalerFromOptions checks that the options recorded for an
// UnmarshalJSONFrom method still have what is expected of them, which
// depends on what encoding/json passes a method: encoding/json's own
// legacy semantics, and UseNumber, DisallowUnknownFields and the string
// option where they apply. A later Go could change these; this test, and
// TestUnmarshal_UnmarshalJSONFromMatchesStdlib, would show it.
func TestUnmarshalerFromOptions(t *testing.T) {
	for i := range 8 {
		var flags ParseFlags
		if i&1 != 0 {
			flags |= UseNumber
		}
		if i&2 != 0 {
			flags |= DisallowUnknownFields
		}
		stringTag := i&4 != 0
		opts := unmarshalerFromOptions(flags, stringTag)
		require.NotNil(t, opts, i)

		legacy, _ := jsonv2.GetOption(opts, stdjson.ReportErrorsWithLegacySemantics)
		require.True(t, legacy, i)
		reject, _ := jsonv2.GetOption(opts, jsonv2.RejectUnknownMembers)
		require.Equal(t, i&2 != 0, reject, i)
		stringify, _ := jsonv2.GetOption(opts, jsonv2.StringifyNumbers)
		require.Equal(t, stringTag, stringify, i)

		// UseNumber has no exported option: what it does is checked.
		var v any
		require.NoError(t, jsonv2.UnmarshalDecode(jsontext.NewDecoder(strings.NewReader("1.5"), opts), &v), i)
		if i&1 != 0 {
			require.Equal(t, stdjson.Number("1.5"), v, i)
		} else {
			require.Equal(t, 1.5, v, i)
		}
	}
}

// TestLegacyUnmarshalError checks that legacyUnmarshalError still converts
// json/v2's errors as encoding/json does, through behavior Go doesn't
// document, and returns any other error as it is.
func TestLegacyUnmarshalError(t *testing.T) {
	opts := unmarshalerFromOptions(0, false)
	var n int

	semantic := &jsonv2.SemanticError{JSONKind: '"', GoType: reflect.TypeFor[int]()}
	var ute *UnmarshalTypeError
	require.ErrorAs(t, legacyUnmarshalError(&n, semantic, opts), &ute)
	require.Equal(t, reflect.TypeFor[int](), ute.Type)
	require.Equal(t, "string", ute.Value)

	syntactic := &jsontext.SyntacticError{Err: io.ErrUnexpectedEOF}
	var se *SyntaxError
	require.ErrorAs(t, legacyUnmarshalError(&n, syntactic, opts), &se)

	unknown := jsonv2.Unmarshal([]byte(`{"unexpected":1}`), &struct{}{}, jsonv2.RejectUnknownMembers(true))
	require.IsType(t, &jsonv2.SemanticError{}, unknown)
	require.EqualError(t, legacyUnmarshalError(&n, unknown, opts), `json: unknown field "unexpected"`)

	nilDest := jsonv2.Unmarshal([]byte(`0`), nil)
	require.IsType(t, &jsonv2.SemanticError{}, nilDest)
	var iue *InvalidUnmarshalError
	require.ErrorAs(t, legacyUnmarshalError(&n, nilDest, opts), &iue)

	other := errors.New("other")
	require.Same(t, other, legacyUnmarshalError(&n, other, opts))
}
