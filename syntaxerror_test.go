package jsoncolor_test

import (
	"io"
	"strings"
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

// TestParse_LeadingZero checks that a number with a leading zero, decoded
// into an integer, is the 0, as for any other type, and what follows it the
// caller's: Parse returns it as the rest, and Unmarshal reports it as input
// after the value, with encoding/json's message.
func TestParse_LeadingZero(t *testing.T) {
	for _, in := range []string{"00", "01", "-01"} {
		var i int
		r, err := jsoncolor.Parse([]byte(in), &i, 0)
		require.NoError(t, err, in)
		require.Equal(t, in[len(in)-1:], string(r), in)
		require.Zero(t, i)

		var u uint
		r, err = jsoncolor.Parse([]byte(in), &u, 0)
		if in[0] != '-' {
			require.NoError(t, err, in)
			require.Equal(t, in[len(in)-1:], string(r), in)
		}

		err = jsoncolor.Unmarshal([]byte(in), &i)
		require.EqualError(t, err, "invalid character '"+in[len(in)-1:]+"' after top-level value", in)
	}
	var a []int
	err := jsoncolor.Unmarshal([]byte(`[01]`), &a)
	require.EqualError(t, err, "invalid character '1' after array element")
}

// eofMethod's UnmarshalJSON returns io.EOF.
type eofMethod struct{}

func (*eofMethod) UnmarshalJSON([]byte) error { return io.EOF }

// TestUnmarshal_MethodEOFOffset checks that the *SyntaxError for io.EOF from
// a decoding method has the end of the input as its Offset, as in
// encoding/json: of the whole input for Unmarshal, and of the value for a
// Decoder.
func TestUnmarshal_MethodEOFOffset(t *testing.T) {
	var se *jsoncolor.SyntaxError
	for _, in := range []string{` 1  `, `{"B":1,"E":[1,2,3]}`} {
		err := jsoncolor.Unmarshal([]byte(in), new(struct {
			B int
			E eofMethod
		}))
		if in[1] == '1' {
			err = jsoncolor.Unmarshal([]byte(in), new(eofMethod))
		}
		require.ErrorAs(t, err, &se, in)
		require.Equal(t, "unexpected end of JSON input", se.Error())
		require.Equal(t, int64(len(in)), se.Offset, in)
	}

	// Parse reports it at the end of the value, as a Decoder does, and
	// not of what follows it.
	for _, in := range []string{`{} 123`, ` {}  1234567890`, `{}[1,]`, `{}  `} {
		r, err := jsoncolor.Parse([]byte(in), new(eofMethod), 0)
		require.ErrorAs(t, err, &se, in)
		require.Equal(t, int64(len(in)-len(strings.TrimLeft(in, " "))+2), se.Offset, in)
		require.Equal(t, strings.TrimLeft(strings.TrimLeft(in, " ")[2:], " "), string(r), in)
	}

	dec := jsoncolor.NewDecoder(strings.NewReader(`7 123 8`))
	var e eofMethod
	require.ErrorAs(t, dec.Decode(&e), &se)
	require.Equal(t, int64(1), se.Offset)
	require.ErrorAs(t, dec.Decode(&e), &se)
	require.Equal(t, int64(3), se.Offset)
}
