package jsoncolor

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestAppendEscapeLineTerminators checks that U+2028 and U+2029 are
// escaped wherever they are in the input, and that other bytes, including
// an 0xE2 that doesn't start either, are kept.
func TestAppendEscapeLineTerminators(t *testing.T) {
	for in, want := range map[string]string{
		"":                     "",
		"abc":                  "abc",
		"\u2028":               `\u2028`,
		"a\u2029":              `a\u2029`,
		"\u2028\u2029\u2028":   `\u2028\u2029\u2028`,
		"x\u2027\u202a\u20acy": "x\u2027\u202a\u20acy",
		"\xe2":                 "\xe2",
		"a\xe2":                "a\xe2",
		"\xe2\x80":             "\xe2\x80",
		"\xe2\u2028":           "\xe2\\u2028",
		"\xe2\xe2\x80\xa9z":    "\xe2\\u2029z",
	} {
		got := appendEscapeLineTerminators([]byte("pre"), []byte(in))
		require.Equal(t, "pre"+want, string(got), "%q", in)
	}
}
