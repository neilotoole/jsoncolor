package jsoncolor_test

import (
	"errors"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// TestUnmarshal_StringOption pins how a struct field with the string
// option decodes, as Go 1.27's encoding/json does (#90), in both
// experiment modes. TestUnmarshal_StringOptionMatchesStdlib compares many
// more inputs with encoding/json directly, under the jsonv2 experiment.
func TestUnmarshal_StringOption(t *testing.T) {
	type T struct {
		I int     `json:",string"`
		U uint8   `json:",string"`
		F float64 `json:",string"`
		B bool    `json:",string"`
		S string  `json:",string"`
		P *int    `json:",string"`
	}

	// Numbers are parsed in Go's syntax; a quoted string is a JSON string.
	var v T
	require.NoError(t, jsoncolor.Unmarshal([]byte(`{"I":"+012","U":"255","F":"NaN","B":"false","S":"\"a\\u00e9\"","P":"-3"}`), &v))
	require.Equal(t, 12, v.I)
	require.Equal(t, uint8(255), v.U)
	require.True(t, v.F != v.F, "NaN")
	require.False(t, v.B)
	require.Equal(t, "a\u00e9", v.S)
	require.Equal(t, -3, *v.P)

	// null, bare or quoted, leaves a value as it is; a pointer is set to
	// nil by either.
	n := 5
	v = T{I: 1, U: 2, F: 3, B: true, S: "s", P: &n}
	require.NoError(t, jsoncolor.Unmarshal([]byte(`{"I":null,"U":"null","F":"null","B":"null","S":"null","P":"null"}`), &v))
	require.Equal(t, T{I: 1, U: 2, F: 3, B: true, S: "s"}, v)
	v.P = &n
	require.NoError(t, jsoncolor.Unmarshal([]byte(`{"P":null}`), &v))
	require.Nil(t, v.P)

	for _, tc := range []struct {
		in, value string
		syntax    bool // wraps strconv.ErrSyntax
		syntaxErr bool // wraps a *SyntaxError
	}{
		// A value that isn't a JSON string is named by its kind.
		{`{"I":12}`, "number", false, false},
		{`{"I":true}`, "bool", false, false},
		{`{"I":{}}`, "object", false, false},
		{`{"S":[1]}`, "array", false, false},
		// A number that doesn't parse is named with the string's content.
		{`{"I":"abc"}`, "number abc", false, false},
		{`{"I":" 1"}`, "number  1", false, false},
		{`{"I":"1.5"}`, "number 1.5", false, false},
		{`{"U":"256"}`, "number 256", false, false},
		{`{"F":"1e400"}`, "number 1e400", false, false},
		{`{"I":"\"1\""}`, `number "1"`, false, false},
		// A bool that isn't "true" or "false" is named with the string.
		{`{"B":"1"}`, `string "1"`, true, false},
		{`{"B":"TRUE"}`, `string "TRUE"`, true, false},
		// A string that isn't one JSON string wraps the syntax error.
		{`{"S":"abc"}`, "string", false, true},
		{`{"S":"\"a\"b"}`, "string", false, true},
		{`{"S":"\"\\ud800\""}`, "string", false, true},
		{`{"S":""}`, "string", false, true},
	} {
		v := T{I: 1, U: 2, F: 3, B: true, S: "s"}
		err := jsoncolor.Unmarshal([]byte(tc.in), &v)
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, err, &te, tc.in)
		require.Equal(t, tc.value, te.Value, tc.in)
		require.Equal(t, tc.syntax, errors.Is(err, strconv.ErrSyntax), tc.in)
		var se *jsoncolor.SyntaxError
		require.Equal(t, tc.syntaxErr, errors.As(err, &se), tc.in)
		require.Equal(t, T{I: 1, U: 2, F: 3, B: true, S: "s"}, v, tc.in)
	}
}

// TestUnmarshal_StringOptionStringAllocs checks that a string field with
// the string option doesn't copy what it decodes: it allocates no more
// than a field without the option decoding the same JSON string, plus the
// buffer for unescaping its content, if that has escapes.
func TestUnmarshal_StringOptionStringAllocs(t *testing.T) {
	type (
		withOption struct {
			X string `json:",string"`
		}
		without struct {
			X string
		}
	)
	for _, tc := range []struct {
		in    string
		extra float64
	}{
		{`{"X":"\"hello, this is a decoded string\""}`, 0},
		{`{"X":"\"hello, this is a decoded string\\n\""}`, 1},
	} {
		doc := []byte(tc.in)
		var w withOption
		var wo without
		got := testing.AllocsPerRun(100, func() { _ = jsoncolor.Unmarshal(doc, &w) })
		want := testing.AllocsPerRun(100, func() { _ = jsoncolor.Unmarshal(doc, &wo) })
		require.LessOrEqual(t, got, want+tc.extra, tc.in)
	}
}
