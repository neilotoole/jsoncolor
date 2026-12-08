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

// TestEncode_TrustedInvalidLineTerminatorsHTML checks that U+2028 and
// U+2029 are escaped wherever they are in a trusted RawMessage that isn't
// valid JSON, also with EscapeHTML, whose escaping applies only in what
// look like strings: outside them, and after a backslash.
func TestEncode_TrustedInvalidLineTerminatorsHTML(t *testing.T) {
	for in, want := range map[string]string{
		"?\u2028<>&\u2029":    `?\u2028<>&\u2029`,
		"[\"<\u2028\",\u2029": `["\u003c\u2028",\u2029`,
		"[\"\\\u2028\"":       `["\\u2028"`,
	} {
		for _, ind := range []*jsoncolor.Indenter{nil, jsoncolor.NewIndenter("", "  ")} {
			got, err := jsoncolor.Append(nil, jsoncolor.RawMessage(in),
				jsoncolor.TrustRawMessage|jsoncolor.EscapeHTML, nil, ind)
			require.NoError(t, err, "%q", in)
			require.Equal(t, want, string(got), "%q", in)
		}
	}
}

// sharedJSON's MarshalJSON returns the bytes it holds, not a copy.
type sharedJSON struct{ b []byte }

func (s sharedJSON) MarshalJSON() ([]byte, error) { return s.b, nil }

// TestAppend_RawMessageInSpareCapacity checks that a RawMessage passed to
// Append in the spare capacity of the buffer it writes to, or a MarshalJSON
// method's output there, is read before it is overwritten, when the output is longer than the input: by escapes,
// colors or indentation.
func TestAppend_RawMessageInSpareCapacity(t *testing.T) {
	for _, in := range []string{
		"\"a\u2028b\"",
		"[\"a\u2028b\", 2, \"<&>\"]",
		`{"k": [1, {"x": "y"}], "z": null}`,
	} {
		for _, tc := range []struct {
			name  string
			flags jsoncolor.AppendFlags
			clrs  *jsoncolor.Colors
			ind   *jsoncolor.Indenter
		}{
			{"plain", 0, nil, nil},
			{"trusted", jsoncolor.TrustRawMessage, nil, nil},
			{"html", jsoncolor.EscapeHTML, nil, nil},
			{"colors", 0, jsoncolor.DefaultColors(), nil},
			{"indent", 0, nil, jsoncolor.NewIndenter("", "  ")},
		} {
			want, err := jsoncolor.Append(nil, jsoncolor.RawMessage(in), tc.flags, tc.clrs, tc.ind)
			require.NoError(t, err)

			buf := append(make([]byte, 0, 4*len(in)), in...)
			got, err := jsoncolor.Append(buf[:0], jsoncolor.RawMessage(buf), tc.flags, tc.clrs, tc.ind)
			require.NoError(t, err, "%s %q", tc.name, in)
			require.Equal(t, string(want), string(got), "%s %q", tc.name, in)

			// So is the output of a MarshalJSON method.
			buf = append(make([]byte, 0, 4*len(in)), in...)
			got, err = jsoncolor.Append(buf[:0], sharedJSON{buf}, tc.flags, tc.clrs, tc.ind)
			require.NoError(t, err, "MarshalJSON %s %q", tc.name, in)
			require.Equal(t, string(want), string(got), "MarshalJSON %s %q", tc.name, in)

		}
	}
}
