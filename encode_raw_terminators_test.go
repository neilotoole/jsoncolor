package jsoncolor_test

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// TestEncode_RawMessageLineTerminators checks that U+2028 and U+2029 in a
// RawMessage's strings and keys are escaped also without HTML escaping, as
// Go 1.27's encoding/json does, in both experiment modes, with colors, and
// for a trusted RawMessage that isn't valid JSON.
func TestEncode_RawMessageLineTerminators(t *testing.T) {
	raw := jsoncolor.RawMessage("{\"k\u2029\": [\"a\u2028b\", 1]}")
	const want = `{"k\u2029":["a\u2028b",1]}`

	got, err := jsoncolor.Append(nil, raw, 0, nil, nil)
	require.NoError(t, err)
	require.Equal(t, want, string(got))

	var buf bytes.Buffer
	enc := jsoncolor.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	require.NoError(t, enc.Encode(raw))
	require.Equal(t, want+"\n", buf.String())

	got, err = jsoncolor.Append(nil, raw, 0, jsoncolor.DefaultColors(), nil)
	require.NoError(t, err)
	require.NotContains(t, string(got), "\u2028")
	require.NotContains(t, string(got), "\u2029")
	require.Contains(t, string(got), `a\u2028b`)
	require.Contains(t, string(got), `k\u2029`)

	// A trusted RawMessage that isn't valid JSON is written as it is,
	// compact or indented, but for the escapes.
	bad := jsoncolor.RawMessage("{\"a\u2028\": ")
	got, err = jsoncolor.Append(nil, bad, jsoncolor.TrustRawMessage, nil, nil)
	require.NoError(t, err)
	require.Equal(t, `{"a\u2028": `, string(got))
	got, err = jsoncolor.Append(nil, bad, jsoncolor.TrustRawMessage, nil, jsoncolor.NewIndenter("", "  "))
	require.NoError(t, err)
	require.Equal(t, `{"a\u2028": `, string(got))
}
