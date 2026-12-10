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
		// new returns a new value to decode into, and a function that
		// returns the RawMessage decoded into it.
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

// TestTokenizer_ValueAppend: a Tokenizer's Value points into its input,
// with a capacity of its length, so that appending to it doesn't write over
// the tokens after it, which Next reads (#157). That holds for every kind
// of token, and after Reset.
func TestTokenizer_ValueAppend(t *testing.T) {
	const doc = ` [1, -2.5e3, "a\\nb", true, false, null, {"k": [] }] `
	want := []string{
		"[", "1", ",", "-2.5e3", ",", `"a\\nb"`, ",", "true", ",", "false", ",", "null", ",",
		"{", `"k"`, ":", "[", "]", "}", "]",
	}
	in := []byte(doc)
	tok := jsoncolor.NewTokenizer(in)
	for round := range 2 {
		var got []string
		next := 0
		for tok.Next() {
			v := tok.Value
			require.Equal(t, len(v), cap(v))
			// In the input itself, after the previous token.
			off := int(uintptr(unsafe.Pointer(unsafe.SliceData(v))) - uintptr(unsafe.Pointer(unsafe.SliceData(in))))
			require.True(t, off >= next && off+len(v) <= len(in), "not the input itself: offset %d", off)
			next = off + len(v)
			got = append(got, string(v))
			_ = append(v, '9', '9')
		}
		require.NoError(t, tok.Err, "round %d", round)
		require.Equal(t, want, got, "round %d", round)
		require.Equal(t, doc, string(in), "input changed")
		tok.Reset(in)
	}
}
