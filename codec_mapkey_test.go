package jsoncolor_test

import (
	"bytes"
	stdjson "encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// ptrTextKey has a MarshalText method on its pointer, so a *ptrTextKey can
// be a map key.
type ptrTextKey struct{ s string }

func (k *ptrTextKey) MarshalText() ([]byte, error) { return []byte(k.s), nil }

// shapeTextKey is pointer-shaped: a struct of one pointer field.
type shapeTextKey struct{ p *string }

func (k shapeTextKey) MarshalText() ([]byte, error) { return []byte(*k.p), nil }

// TestMarshal_PointerShapedTextKey checks that a map whose key is
// pointer-shaped and has a MarshalText method encodes as with
// encoding/json. v0.10.1 read the key's pointer as the key's address,
// which read invalid memory: "fatal error: out of memory", or a nil
// pointer dereference for a nil key.
func TestMarshal_PointerShapedTextKey(t *testing.T) {
	a, b := "a", "b"
	for _, v := range []any{
		map[*ptrTextKey]int{{s: "b"}: 2, {s: "a"}: 1},
		map[*ptrTextKey]int{nil: 1, {s: "a"}: 2},
		map[*ptrTextKey]*ptrTextKey{{s: "a"}: {s: "x"}},
		map[shapeTextKey]int{{p: &b}: 2, {p: &a}: 1},
		struct{ M map[*ptrTextKey]int }{M: map[*ptrTextKey]int{{s: "a"}: 1}},
	} {
		want, err := stdjson.Marshal(v)
		require.NoError(t, err)
		got, err := jsoncolor.Marshal(v)
		require.NoError(t, err)
		require.Equal(t, string(want), string(got))

		// The colored path writes the same, with colors.
		var buf bytes.Buffer
		enc := jsoncolor.NewEncoder(&buf)
		enc.SetColors(jsoncolor.DefaultColors())
		require.NoError(t, enc.Encode(v))
		require.Equal(t, string(want)+"\n", ansiRe.ReplaceAllString(buf.String(), ""))

		want, err = stdjson.MarshalIndent(v, "", "  ")
		require.NoError(t, err)
		got, err = jsoncolor.MarshalIndent(v, "", "  ")
		require.NoError(t, err)
		require.Equal(t, string(want), string(got))
	}
}
