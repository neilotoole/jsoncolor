package colors_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor/colors"
)

func TestRaw(t *testing.T) {
	c := colors.Raw("<", ">")
	require.Equal(t, "<", c.Prefix())
	require.Equal(t, ">", c.Suffix())
	require.False(t, c.IsZero())

	c = colors.Raw("<", "")
	require.Equal(t, "<", c.Prefix())
	require.Empty(t, c.Suffix())
	require.False(t, c.IsZero())

	for _, c := range []colors.Color{{}, colors.Raw("", ""), colors.Raw("", ">")} {
		require.Equal(t, colors.Color{}, c)
		require.True(t, c.IsZero())
		require.Empty(t, c.Prefix())
		require.Empty(t, c.Suffix())
	}
}

func TestSGR(t *testing.T) {
	require.Equal(t, colors.Color{}, colors.SGR())

	for _, tc := range []struct {
		codes  []int
		prefix string
		suffix string
	}{
		{[]int{1}, "\x1b[1m", "\x1b[22m"},
		{[]int{2}, "\x1b[2m", "\x1b[22m"},
		{[]int{3}, "\x1b[3m", "\x1b[23m"},
		{[]int{4}, "\x1b[4m", "\x1b[24m"},
		{[]int{5}, "\x1b[5m", "\x1b[25m"},
		{[]int{6}, "\x1b[6m", "\x1b[25m"},
		{[]int{7}, "\x1b[7m", "\x1b[27m"},
		{[]int{8}, "\x1b[8m", "\x1b[28m"},
		{[]int{9}, "\x1b[9m", "\x1b[29m"},
		{[]int{30}, "\x1b[30m", "\x1b[39m"},
		{[]int{37}, "\x1b[37m", "\x1b[39m"},
		{[]int{40}, "\x1b[40m", "\x1b[49m"},
		{[]int{47}, "\x1b[47m", "\x1b[49m"},
		{[]int{90}, "\x1b[90m", "\x1b[39m"},
		{[]int{97}, "\x1b[97m", "\x1b[39m"},
		{[]int{100}, "\x1b[100m", "\x1b[49m"},
		{[]int{107}, "\x1b[107m", "\x1b[49m"},

		// Several, each turned off once.
		{[]int{34, 1}, "\x1b[34;1m", "\x1b[39;22m"},
		{[]int{1, 2, 31, 91, 41}, "\x1b[1;2;31;91;41m", "\x1b[22;39;49m"},

		// The numbers of a 256-color or 24-bit color aren't codes.
		{[]int{38, 5, 1}, "\x1b[38;5;1m", "\x1b[39m"},
		{[]int{48, 5, 0}, "\x1b[48;5;0m", "\x1b[49m"},
		{[]int{38, 2, 4, 5, 6}, "\x1b[38;2;4;5;6m", "\x1b[39m"},
		{[]int{48, 2, 0, 0, 0, 4}, "\x1b[48;2;0;0;0;4m", "\x1b[49;24m"},
		{[]int{4, 38, 5, 9, 48, 2, 1, 2, 3, 1}, "\x1b[4;38;5;9;48;2;1;2;3;1m", "\x1b[24;39;49;22m"},

		// Not known, or incomplete.
		{[]int{0}, "\x1b[0m", colors.Reset},
		{[]int{31, 0}, "\x1b[31;0m", colors.Reset},
		{[]int{10}, "\x1b[10m", colors.Reset},
		{[]int{21}, "\x1b[21m", colors.Reset},
		{[]int{39}, "\x1b[39m", colors.Reset},
		{[]int{53, 31}, "\x1b[53;31m", colors.Reset},
		{[]int{98}, "\x1b[98m", colors.Reset},
		{[]int{108}, "\x1b[108m", colors.Reset},
		{[]int{-1}, "\x1b[-1m", colors.Reset},
		{[]int{38}, "\x1b[38m", colors.Reset},
		{[]int{38, 5}, "\x1b[38;5m", colors.Reset},
		{[]int{38, 2, 1, 2}, "\x1b[38;2;1;2m", colors.Reset},
		{[]int{38, 1, 2, 3, 4}, "\x1b[38;1;2;3;4m", colors.Reset},
	} {
		t.Run(fmt.Sprint(tc.codes), func(t *testing.T) {
			in := append([]int(nil), tc.codes...)
			c := colors.SGR(in...)
			require.Equal(t, tc.prefix, c.Prefix())
			require.Equal(t, tc.suffix, c.Suffix())
			require.Equal(t, tc.codes, in, "the codes given are not changed")
		})
	}
}
