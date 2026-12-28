package jsoncolor_test

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// TestDeprecatedNames checks that code that uses the names from before
// v0.12.0 still compiles, and does the same as with the new ones.
func TestDeprecatedNames(t *testing.T) {
	var clrs *jsoncolor.Colors = jsoncolor.DefaultColors() //nolint:staticcheck,govet // the old names are the point
	require.Equal(t, jsoncolor.DefaultPalette(), clrs)

	var buf bytes.Buffer
	enc := jsoncolor.NewEncoder(&buf)
	enc.SetColors(clrs) //nolint:staticcheck,govet // the old names are the point
	require.NoError(t, enc.Encode(1))
	require.Equal(t, "\x1b[36m1\x1b[0m\n", buf.String())

	buf.Reset()
	enc.SetColors(nil) //nolint:staticcheck,govet // the old names are the point
	require.NoError(t, enc.Encode(1))
	require.Equal(t, "1\n", buf.String())
}
