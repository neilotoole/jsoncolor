package fatihcolor_test

import (
	"bytes"
	"testing"

	"github.com/fatih/color"
	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
	"github.com/neilotoole/jsoncolor/colors"
	"github.com/neilotoole/jsoncolor/helper/fatihcolor"
)

func TestToCoreColor(t *testing.T) {
	for _, tc := range []struct {
		name           string
		in             *color.Color
		prefix, suffix string
	}{
		{"nil", nil, "", ""},
		{"no_codes", color.New(), "\x1b[m", colors.Reset},
		{"foreground", color.New(color.FgYellow), "\x1b[33m", "\x1b[39m"},
		{"bold", color.New(color.FgBlue, color.Bold), "\x1b[34;1m", "\x1b[39;22m"},
		{"background", color.New(color.FgHiRed, color.BgBlack), "\x1b[91;40m", "\x1b[39;49m"},
		{"256", color.New(38, 5, 196), "\x1b[38;5;196m", "\x1b[39m"},
		{"rgb", color.RGB(255, 128, 0).AddBgRGB(1, 2, 3), "\x1b[38;2;255;128;0;48;2;1;2;3m", "\x1b[39;49m"},
		{"unknown", color.New(color.FgRed, 53), "\x1b[31;53m", colors.Reset},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := fatihcolor.ToCoreColor(tc.in)
			require.Equal(t, tc.prefix, got.Prefix())
			require.Equal(t, tc.suffix, got.Suffix())
		})
	}
}

// TestToCoreColor_Disabled checks that a color converts the same when
// fatih/color has it disabled, and that it stays disabled.
func TestToCoreColor_Disabled(t *testing.T) {
	c := color.New(color.FgRed)
	c.DisableColor()
	require.Equal(t, colors.SGR(31), fatihcolor.ToCoreColor(c))
	require.Equal(t, "x", c.Sprint("x"))
}

func TestToCoreColors(t *testing.T) {
	require.Nil(t, fatihcolor.ToCoreColors(nil))
	require.Equal(t, &jsoncolor.Palette{}, fatihcolor.ToCoreColors(&fatihcolor.Colors{}))

	var buf bytes.Buffer
	enc := jsoncolor.NewEncoder(&buf)
	enc.SetPalette(fatihcolor.ToCoreColors(fatihcolor.DefaultColors()))
	require.NoError(t, enc.Encode(map[string]any{"a": 1}))
	require.Equal(t, "\x1b[1m{\x1b[22m\x1b[34;1m\"a\"\x1b[39;22m\x1b[1m:\x1b[22m\x1b[36m1\x1b[39m\x1b[1m}\x1b[22m\n", buf.String())
}
