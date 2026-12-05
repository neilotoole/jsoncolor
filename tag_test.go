package jsoncolor_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// TestDecoder_DontMatchCaseInsensitiveCaseIgnore verifies that with
// DontMatchCaseInsensitiveStructFields, a field tagged case:ignore (and not
// case:strict) is still decoded from a member whose name matches it only in
// another case, as in json/v2 with case-insensitive matching turned off.
func TestDecoder_DontMatchCaseInsensitiveCaseIgnore(t *testing.T) {
	type T struct {
		A int `json:"a,case:ignore"`
		B int `json:"b"`
		C int `json:"c,case:ignore,case:strict"`
		D int `json:"d,case:strict"`
	}
	const in = `{"A":1,"B":2,"C":3,"D":4}`

	var got T
	dec := jsoncolor.NewDecoder(strings.NewReader(in))
	dec.DontMatchCaseInsensitiveStructFields()
	require.NoError(t, dec.Decode(&got))
	require.Equal(t, T{A: 1}, got)

	got = T{}
	require.NoError(t, jsoncolor.Unmarshal([]byte(in), &got))
	require.Equal(t, T{A: 1, B: 2, C: 3}, got)
}
