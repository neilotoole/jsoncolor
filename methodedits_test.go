package jsoncolor_test

import (
	stdjson "encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

var errEditRejected = errors.New("rejected")

// editText's UnmarshalText overwrites the bytes it gets if edit is set, then
// fails if fail is set.
type editText struct{ edit, fail bool }

func (m *editText) UnmarshalText(b []byte) error {
	if m.edit {
		b[0] = '\n'
	}
	if m.fail {
		return errEditRejected
	}
	return nil
}

// editJSON is as editText, for UnmarshalJSON.
type editJSON struct{ edit, fail bool }

func (m *editJSON) UnmarshalJSON(b []byte) error {
	if m.edit {
		b[1] = '\n'
	}
	if m.fail {
		return errEditRejected
	}
	return nil
}

// TestUnmarshal_MethodEditsInput pins a difference from encoding/json
// (#152). An UnmarshalJSON or UnmarshalText method gets a slice of the
// input, which it can change. jsoncolor checks the input's syntax only
// after decoding fails, so after a method changed it, it reports a
// *SyntaxError about the changed bytes, where encoding/json, which checks
// the input first, returns the method's error, or a later value's. A
// method that leaves the bytes as they are gets encoding/json's error.
func TestUnmarshal_MethodEditsInput(t *testing.T) {
	type pair struct {
		A any
		B int
	}
	tests := []struct {
		name string
		doc  string
		new  func(edit, fail bool) any
	}{
		{"text", `"x"`, func(edit, fail bool) any { return &editText{edit, fail} }},
		{"json", `"x"`, func(edit, fail bool) any { return &editJSON{edit, fail} }},
		// The method succeeds, and the next value fails.
		{"text-later", `{"A":"x","B":"y"}`, func(edit, _ bool) any {
			return &pair{A: &editText{edit: edit}}
		}},
		{"json-later", `{"A":"x","B":"y"}`, func(edit, _ bool) any {
			return &pair{A: &editJSON{edit: edit}}
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			want := stdjson.Unmarshal([]byte(tc.doc), tc.new(true, true))
			require.Error(t, want)
			var syntaxErr *stdjson.SyntaxError
			require.NotErrorAs(t, want, &syntaxErr)

			got := jsoncolor.Unmarshal([]byte(tc.doc), tc.new(false, true))
			require.IsType(t, want, got, "without the edit")
			require.Equal(t, want.Error(), got.Error(), "without the edit")

			got = jsoncolor.Unmarshal([]byte(tc.doc), tc.new(true, true))
			require.ErrorAs(t, got, &syntaxErr, "with the edit")
		})
	}
}
