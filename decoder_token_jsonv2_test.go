//go:build goexperiment.jsonv2

package jsoncolor_test

import (
	stdjson "encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// stdDecoder is encoding/json's Decoder as a tokenDecoder.
type stdDecoder struct{ *stdjson.Decoder }

func (d stdDecoder) Token() (jsoncolor.Token, error) { return d.Decoder.Token() }

// TestDecoder_TokenMatchesStdlib checks that streamCases have
// encoding/json's results, and that jsoncolor gives them (#135). With
// JSONCOLOR_PRINT_STREAM set, it prints them instead.
func TestDecoder_TokenMatchesStdlib(t *testing.T) {
	var b strings.Builder
	for i, c := range streamCases {
		want := streamCalls(stdDecoder{stdjson.NewDecoder(&streamReader{reads: append([]streamRead(nil), c.reads...)})}, c)
		got := streamCalls(jsoncolor.NewDecoder(&streamReader{reads: append([]streamRead(nil), c.reads...)}), c)
		if os.Getenv("JSONCOLOR_PRINT_STREAM") != "" {
			fmt.Fprintf(&b, "%d %#v\n", i, want)
			continue
		}
		require.Equal(t, want, c.want, "case %d: %q: encoding/json", i, c.calls)
		require.Equal(t, want, got, "case %d: %q", i, c.calls)
	}
	if b.Len() > 0 {
		t.Log("\n" + b.String())
	}
}
