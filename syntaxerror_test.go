package jsoncolor_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// TestParse_SyntaxError checks, in both experiment modes, that a syntax
// error has Go 1.27's message and Offset (#116), as encoding/json reports
// it by default, and that Parse, which takes what follows the value as
// the rest, reports a syntax error only within the value.
func TestParse_SyntaxError(t *testing.T) {
	for _, tt := range []struct {
		in, msg string
		offset  int64
	}{
		{`[1 x`, "invalid character 'x' after array element", 4},
		{`{"a" 1`, "invalid character '1' after object key", 6},
		{`[1,]`, "invalid character ']' looking for beginning of value", 4},
		{`[1,`, "unexpected end of JSON input", 3},
		{`"\x"`, "invalid escape sequence `\\x` in string", 3},
		{`12.5e`, "unexpected end of JSON input", 0},
		{`{"a":1,}`, "invalid character '}' looking for beginning of object key string", 8},
	} {
		var v any
		err := jsoncolor.Unmarshal([]byte(tt.in), &v)
		var se *jsoncolor.SyntaxError
		require.ErrorAs(t, err, &se, tt.in)
		require.Equal(t, tt.msg, se.Error(), tt.in)
		require.Equal(t, tt.offset, se.Offset, tt.in)

		_, err = jsoncolor.Parse([]byte(tt.in), &v, 0)
		require.ErrorAs(t, err, &se, tt.in)
		require.Equal(t, tt.msg, se.Error(), tt.in)
	}

	// What follows the value is Unmarshal's error, and not Parse's.
	var v any
	err := jsoncolor.Unmarshal([]byte(`1 x`), &v)
	require.EqualError(t, err, "invalid character 'x' after top-level value")
	r, err := jsoncolor.Parse([]byte(`1 x`), &v, 0)
	require.NoError(t, err)
	require.Equal(t, "x", string(r))
}
