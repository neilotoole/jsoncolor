package jsoncolor_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// TestDecoder_DontMatchCaseInsensitiveOverridesCaseIgnore verifies that
// DontMatchCaseInsensitiveStructFields keeps its documented contract, exact
// matches only, also for a field tagged case:ignore, which otherwise
// matches a member's name in another case.
func TestDecoder_DontMatchCaseInsensitiveOverridesCaseIgnore(t *testing.T) {
	type T struct {
		A int `json:"a,case:ignore"`
		B int `json:"b"`
	}
	const in = `{"A":1,"B":2}`

	var got T
	dec := jsoncolor.NewDecoder(strings.NewReader(in))
	dec.DontMatchCaseInsensitiveStructFields()
	require.NoError(t, dec.Decode(&got))
	require.Equal(t, T{}, got)

	dec = jsoncolor.NewDecoder(strings.NewReader(in))
	dec.DontMatchCaseInsensitiveStructFields()
	dec.DisallowUnknownFields()
	require.EqualError(t, dec.Decode(&got), `json: unknown field "A"`)

	got = T{}
	require.NoError(t, jsoncolor.Unmarshal([]byte(in), &got))
	require.Equal(t, T{A: 1, B: 2}, got)
}
