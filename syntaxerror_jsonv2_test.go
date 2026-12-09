//go:build goexperiment.jsonv2

package jsoncolor_test

import (
	stdjson "encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// syntaxErrorInputs are malformed JSON inputs, of each kind of syntax
// error.
var syntaxErrorInputs = []string{
	``, ` `, `[1 x`, `{"a" 1`, `[1,]`, `{"a":1,}`, `1 x`, `[1,`, `"\x"`, `"abc`,
	`tru`, `[tru`, `nul`, `{"a`, `{"a":`, `[`, `{`, `1e`, `[1.`, `-`, `12.5e`,
	`[1,2e`, `0.`, `00`, `-0.`, `01`, `[1 2]`, `{"a":1 "b":2}`, `{"a":1]`, `[1}`,
	`{1:2}`, `{"a"}`, `[,1]`, `"\ud800"x`, "[\"\x01\"]", "\xff", `[1,{"a":[2,}]`,
	`  [1, 2, 3+]`, `{"X": "foo", "Y"}`, `{"X":12x}`, `{"F3": -}`, " 42 \x01",
	`{"a":"b",}`, `[1,2,3]]`, `{}}`, `"a" "b"`, `[1e1000x]`, `{"é":é}`,
}

// TestUnmarshal_SyntaxErrorMatchesStdlib checks that a *SyntaxError from
// Unmarshal has encoding/json's message and Offset (#116), whatever the
// target.
func TestUnmarshal_SyntaxErrorMatchesStdlib(t *testing.T) {
	targets := []func() any{newOf[any](), newOf[[]int](), newOf[map[string]int](), newOf[struct{ A, B int }](), newOf[int]()}
	for _, in := range syntaxErrorInputs {
		for _, mk := range targets {
			wantErr := stdjson.Unmarshal([]byte(in), mk())
			gotErr := jsoncolor.Unmarshal([]byte(in), mk())
			var want, got *stdjson.SyntaxError
			require.True(t, errors.As(wantErr, &want), "%q: %v", in, wantErr)
			require.ErrorAs(t, gotErr, &got, "%q", in)
			require.Equal(t, want.Error(), got.Error(), "%q", in)
			require.Equal(t, want.Offset, got.Offset, "%q", in)
		}
	}
}

// TestDecoder_SyntaxErrorMatchesStdlib checks that a *SyntaxError from a
// Decoder has encoding/json's message, and its Offset in the stream.
func TestDecoder_SyntaxErrorMatchesStdlib(t *testing.T) {
	for _, in := range syntaxErrorInputs {
		in := `{"ok":1}  [2]` + "\n" + in
		std := stdjson.NewDecoder(strings.NewReader(in))
		dec := jsoncolor.NewDecoder(strings.NewReader(in))
		for range 4 {
			var a, b any
			wantErr, gotErr := std.Decode(&a), dec.Decode(&b)
			require.Equal(t, a, b, "%q", in)
			var want, got *stdjson.SyntaxError
			if !errors.As(wantErr, &want) {
				require.Equal(t, wantErr, gotErr, "%q", in)
				if wantErr != nil {
					break
				}
				continue
			}
			require.ErrorAs(t, gotErr, &got, "%q", in)
			require.Equal(t, want.Error(), got.Error(), "%q", in)
			require.Equal(t, want.Offset, got.Offset, "%q", in)
			break
		}
	}
}
