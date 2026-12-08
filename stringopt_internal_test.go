package jsoncolor

import (
	"math/rand/v2"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestParseDecimal checks that parseDecimal accepts exactly an optional
// '-' and 1 to 19 decimal digits, giving strconv.ParseUint's value for the
// digits, on chosen and random input.
func TestParseDecimal(t *testing.T) {
	inputs := []string{
		"", "-", "+", "0", "-0", "00", "007", "-007", "+7", "1_0", " 1", "1 ", "0x1",
		"123456789012345678", "-123456789012345678", "999999999999999999",
		"1234567890123456789", "9223372036854775807", "-9223372036854775808",
		"0000000000000000001", "9999999999999999999", "-9999999999999999999",
		"18446744073709551615", "00000000000000000001", "١",
	}
	const alphabet = "0123456789012345678901234567890123456789-+ _x"
	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // test input
	for range 100000 {
		b := make([]byte, r.IntN(21))
		for i := range b {
			b[i] = alphabet[r.IntN(len(alphabet))]
		}
		inputs = append(inputs, string(b))
	}

	simple := regexp.MustCompile(`^-?[0-9]{1,19}$`)
	for _, s := range inputs {
		n, neg, ok := parseDecimal(s)
		require.Equal(t, simple.MatchString(s), ok, "%q", s)
		if ok {
			digits, isNeg := strings.CutPrefix(s, "-")
			require.Equal(t, isNeg, neg, "%q", s)
			want, err := strconv.ParseUint(digits, 10, 64)
			require.NoError(t, err, "%q", s)
			require.Equal(t, want, n, "%q", s)
		}
	}
}
