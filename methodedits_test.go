package jsoncolor_test

import (
	stdjson "encoding/json"
	"errors"
	"fmt"
	"strings"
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
// input, which it can change. jsoncolor checks the input's syntax after
// decoding fails, so after a method changed it, it reports a *SyntaxError
// about the changed bytes, where encoding/json, which checks the input
// first, returns the method's error, or a later value's. A method that
// leaves the bytes as they are gets encoding/json's error.
func TestUnmarshal_MethodEditsInput(t *testing.T) {
	type pair struct {
		A any
		B int
	}
	tests := []struct {
		name string
		doc  string
		new  func(edit, fail bool) any
		// later is set if a later value fails, rather than the method.
		later bool
		// offset is that of the *SyntaxError for the changed bytes: past
		// the newline the method writes.
		offset int64
	}{
		{"text", `"x"`, func(edit, fail bool) any { return &editText{edit, fail} }, false, 2},
		{"json", `"x"`, func(edit, fail bool) any { return &editJSON{edit, fail} }, false, 2},
		// The method succeeds, and the next value fails.
		{"text-later", `{"A":"x","B":"y"}`, func(edit, _ bool) any {
			return &pair{A: &editText{edit: edit}}
		}, true, 7},
		{"json-later", `{"A":"x","B":"y"}`, func(edit, _ bool) any {
			return &pair{A: &editJSON{edit: edit}}
		}, true, 7},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := []byte(tc.doc)
			want := stdjson.Unmarshal(in, tc.new(true, true))
			require.NotEqual(t, tc.doc, string(in), "the method wasn't called")
			if tc.later {
				var typeErr *stdjson.UnmarshalTypeError
				require.ErrorAs(t, want, &typeErr)
				require.Equal(t, "B", typeErr.Field)
			} else {
				require.ErrorIs(t, want, errEditRejected)
			}

			got := jsoncolor.Unmarshal([]byte(tc.doc), tc.new(false, true))
			require.IsType(t, want, got, "without the edit")
			require.Equal(t, want.Error(), got.Error(), "without the edit")

			got = jsoncolor.Unmarshal([]byte(tc.doc), tc.new(true, true))
			var syntaxErr *stdjson.SyntaxError
			require.ErrorAs(t, got, &syntaxErr, "with the edit")
			require.Equal(t, "invalid character '\\n' in string", syntaxErr.Error())
			require.Equal(t, tc.offset, syntaxErr.Offset)
		})
	}
}

// appendJSON's UnmarshalJSON appends to the slice it gets, which, if its
// capacity reached the input after the value, would write over that input.
type appendJSON struct{ N int }

func (a *appendJSON) UnmarshalJSON(b []byte) error {
	if cap(b) != len(b) {
		return fmt.Errorf("cap %d, len %d", cap(b), len(b))
	}
	a.N = len(b)
	_ = append(b, `,"B":9`...)
	return nil
}

// appendText is as appendJSON, for UnmarshalText, also as a map key.
type appendText string

func (a *appendText) UnmarshalText(b []byte) error {
	if cap(b) != len(b) {
		return fmt.Errorf("cap %d, len %d", cap(b), len(b))
	}
	*a = appendText(b)
	_ = append(b, `ZZZ"`...)
	return nil
}

// TestUnmarshal_MethodAppends: an UnmarshalJSON or UnmarshalText method
// that appends to the slice it gets doesn't change the input that follows
// its value, since the slice's capacity is its length. In Go 1.27's
// encoding/json, too, appending can't reach that input. With GOEXPERIMENT=nojsonv2, encoding/json's older
// implementation doesn't cap it, and decodes these differently, or panics.
func TestUnmarshal_MethodAppends(t *testing.T) {
	type jsonField struct {
		A appendJSON
		B int
	}
	type textField struct {
		A appendText
		B string
	}
	tests := []struct {
		name string
		doc  string
		new  func() any
		want any
	}{
		{"json-field", `{"A":1,"B":2}`, func() any { return new(jsonField) },
			&jsonField{A: appendJSON{1}, B: 2}},
		{"text-field", `{"A":"abc","B":"def"}`, func() any { return new(textField) },
			&textField{A: "abc", B: "def"}},
		{"json-elems", `[1,22,3]`, func() any { return new([]appendJSON) },
			&[]appendJSON{{1}, {2}, {1}}},
		{"text-elems", `["a","bc"]`, func() any { return new([]appendText) },
			&[]appendText{"a", "bc"}},
		{"text-keys", `{"a":1,"bc":2}`, func() any { return new(map[appendText]int) },
			&map[appendText]int{"a": 1, "bc": 2}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.new()
			require.NoError(t, jsoncolor.Unmarshal([]byte(tc.doc), got))
			require.Equal(t, tc.want, got)

			got = tc.new()
			require.NoError(t, jsoncolor.NewDecoder(strings.NewReader(tc.doc)).Decode(got))
			require.Equal(t, tc.want, got)
		})
	}
}
