package jsoncolor_test

import (
	"testing"
	"unsafe"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// TestParse_ZeroCopyRawMessageAppend: a RawMessage decoded with
// DontCopyRawMessage, as with ZeroCopy, points into the input, with a
// capacity of its length, so that appending to it doesn't write over the
// input after it, which Parse returns as the rest or decodes next (#156).
func TestParse_ZeroCopyRawMessageAppend(t *testing.T) {
	tests := []struct {
		name string
		doc  string
		// raw returns the RawMessage decoded, from a new value to decode
		// into.
		new func() (any, func() jsoncolor.RawMessage)
		// at is the offset of the RawMessage in the input.
		at int
	}{
		{"top", `1 2`, func() (any, func() jsoncolor.RawMessage) {
			var raw jsoncolor.RawMessage
			return &raw, func() jsoncolor.RawMessage { return raw }
		}, 0},
		{"field", `{"A":[1],"B":2}`, func() (any, func() jsoncolor.RawMessage) {
			var v struct {
				A jsoncolor.RawMessage
				B int
			}
			return &v, func() jsoncolor.RawMessage { return v.A }
		}, 5},
	}
	for _, f := range []struct {
		name  string
		flags jsoncolor.ParseFlags
	}{{"DontCopyRawMessage", jsoncolor.DontCopyRawMessage}, {"ZeroCopy", jsoncolor.ZeroCopy}} {
		flags := f.flags
		for _, tc := range tests {
			t.Run(f.name+"/"+tc.name, func(t *testing.T) {
				in := []byte(tc.doc)
				v, raw := tc.new()
				rest, err := jsoncolor.Parse(in, v, flags)
				require.NoError(t, err)
				r := raw()
				require.Equal(t, len(r), cap(r))
				require.Same(t, unsafe.SliceData(in[tc.at:]), unsafe.SliceData(r), "not the input itself")

				restBefore := string(rest)
				_ = append(r, `,"B":9`...)
				require.Equal(t, tc.doc, string(in), "input changed")
				require.Equal(t, restBefore, string(rest), "rest changed")
			})
		}
	}
}

// TestTokenizer_ValueAppend: a Tokenizer's Value has a capacity of its
// length, so that appending to it doesn't write over the tokens after it,
// which Next reads (#157).
func TestTokenizer_ValueAppend(t *testing.T) {
	const doc = `[1,"a",true,null,{"k":2}]`
	in := []byte(doc)
	var got []string
	tok := jsoncolor.NewTokenizer(in)
	for tok.Next() {
		require.Equal(t, len(tok.Value), cap(tok.Value))
		got = append(got, string(tok.Value))
		_ = append(tok.Value, '9', '9')
	}
	require.NoError(t, tok.Err)
	require.Equal(t, []string{
		"[", "1", ",", `"a"`, ",", "true", ",", "null", ",", "{", `"k"`, ":", "2", "}", "]",
	}, got)
	require.Equal(t, doc, string(in), "input changed")
}
