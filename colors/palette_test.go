package colors_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
	"github.com/neilotoole/jsoncolor/colors"
)

// TestDefault checks that each call returns a new palette, so that changing
// one doesn't change the default.
func TestDefault(t *testing.T) {
	a, b := colors.Default(), colors.Default()
	require.Equal(t, a, b)
	require.NotSame(t, a, b)
	a.Number = a.String
	require.Equal(t, b, colors.Default())
	require.Equal(t, b, jsoncolor.DefaultPalette())
}

// TestRootAliases checks that the root package takes this package's types.
func TestRootAliases(t *testing.T) {
	var palette *jsoncolor.Palette = colors.Default() //nolint:staticcheck // the type is the point
	var _ colors.Color = jsoncolor.Color{}            //nolint:staticcheck // the type is the point

	var buf bytes.Buffer
	enc := jsoncolor.NewEncoder(&buf)
	enc.SetPalette(palette)
	require.NoError(t, enc.Encode(1))
	require.Equal(t, "\x1b[36m1\x1b[0m\n", buf.String())
}

type text string

func (t text) MarshalText() ([]byte, error) { return []byte(t), nil }

// TestDefault_Output pins the output for each of the default colors.
func TestDefault_Output(t *testing.T) {
	for _, tc := range []struct {
		in   any
		want string
	}{
		{nil, "\x1b[2mnull\x1b[0m"},
		{true, "\x1b[1mtrue\x1b[0m"},
		{1, "\x1b[36m1\x1b[0m"},
		{"a", "\x1b[32m\"a\"\x1b[0m"},
		{[]byte("a"), "\x1b[2m\"YQ==\"\x1b[0m"},
		{time.Date(2000, 1, 2, 3, 4, 5, 0, time.UTC), "\x1b[32;2m\"2000-01-02T03:04:05Z\"\x1b[0m"},
		{text("a"), "\x1b[32m\"a\"\x1b[0m"},
		{map[string][]int{"a": {1, 2}}, "{\x1b[34;1m\"a\"\x1b[0m:[\x1b[36m1\x1b[0m,\x1b[36m2\x1b[0m]}"},
	} {
		var buf bytes.Buffer
		enc := jsoncolor.NewEncoder(&buf)
		enc.SetPalette(colors.Default())
		require.NoError(t, enc.Encode(tc.in))
		require.Equal(t, tc.want+"\n", buf.String())
	}
}
