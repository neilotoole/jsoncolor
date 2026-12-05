//go:build goexperiment.jsonv2

package jsoncolor

// compactError reproduces Go 1.27's default encoding/json Compact errors,
// so these tests compare the two, which needs the jsonv2 experiment.

import (
	"bytes"
	stdjson "encoding/json"
	"errors"
	"math/rand/v2"
	"strings"
	"testing"
)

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
