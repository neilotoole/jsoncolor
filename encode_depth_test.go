package jsoncolor_test

import (
	"bytes"
	stdjson "encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// deepMarshaler's MarshalJSON method returns its JSON arrays.
type deepMarshaler struct{ n int }

func (m deepMarshaler) MarshalJSON() ([]byte, error) { return []byte(deepArrays(m.n)), nil }

// TestMarshal_DeepRawJSON checks that MarshalJSON output and a RawMessage
// nested far past what the stack holds, which overflowed it in v0.10.1,
// ending the process, fail with the *SyntaxError for input nested too
// deeply, in an *UnsupportedValueError, as other invalid raw JSON does. As
// in encoding/json, raw JSON nested maxDecodeDepth deep is encoded, and one
// level more fails.
func TestMarshal_DeepRawJSON(t *testing.T) {
	for _, n := range []int{maxDecodeDepth + 1, 3_000_000} {
		for _, v := range []any{deepMarshaler{n}, jsoncolor.RawMessage(deepArrays(n)), []any{deepMarshaler{n}}} {
			_, err := jsoncolor.Marshal(v)
			requireRawDepthError(t, err)
			_, err = stdjson.Marshal(v)
			require.Error(t, err)

			enc := jsoncolor.NewEncoder(&bytes.Buffer{})
			enc.SetColors(jsoncolor.DefaultColors())
			enc.SetIndent("", "  ")
			requireRawDepthError(t, enc.Encode(v))
		}
	}

	for _, v := range []any{deepMarshaler{maxDecodeDepth}, jsoncolor.RawMessage(deepArrays(maxDecodeDepth))} {
		b, err := jsoncolor.Marshal(v)
		require.NoError(t, err)
		want, err := stdjson.Marshal(v)
		require.NoError(t, err)
		require.Equal(t, string(want), string(b))
	}

	// A trusted RawMessage isn't checked, and is written as it is.
	var buf bytes.Buffer
	enc := jsoncolor.NewEncoder(&buf)
	enc.SetTrustRawMessage(true)
	deep := deepArrays(3_000_000)
	require.NoError(t, enc.Encode(jsoncolor.RawMessage(deep)))
	require.Equal(t, deep+"\n", buf.String())
}

// requireRawDepthError requires err to be the error for raw JSON nested too
// deeply.
func requireRawDepthError(t *testing.T, err error) {
	t.Helper()
	var uve *jsoncolor.UnsupportedValueError
	require.ErrorAs(t, err, &uve)
	require.True(t, strings.HasPrefix(uve.Str, maxDepthPrefix), uve.Str)
}
