package jsoncolor_test

import (
	"encoding/base64"
	"fmt"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// TestUnmarshal_InvalidTargetFirst checks that Unmarshal and Parse report a
// target that isn't a non-nil pointer before the input's syntax, as Go
// 1.27's encoding/json does (#90). They used to return a *SyntaxError for
// malformed input.
func TestUnmarshal_InvalidTargetFirst(t *testing.T) {
	var nilPtr *int
	for _, in := range []string{"", "  ", "\xad", "0\x93", "-00", "{", `[1,]`, "1 x", "1", `{"a":1}`} {
		for _, target := range []any{nil, 0, nilPtr, map[string]int{}} {
			msg := fmt.Sprintf("%q into %T", in, target)
			var ie *jsoncolor.InvalidUnmarshalError
			err := jsoncolor.Unmarshal([]byte(in), target)
			require.ErrorAs(t, err, &ie, msg)
			require.Equal(t, reflect.TypeOf(target), ie.Type, msg)

			_, err = jsoncolor.Parse([]byte(in), target, 0)
			require.ErrorAs(t, err, &ie, msg)
		}
	}
}

// invalidTarget has an UnmarshalJSON that returns an *InvalidUnmarshalError.
type invalidTarget struct{}

func (*invalidTarget) UnmarshalJSON([]byte) error {
	return &jsoncolor.InvalidUnmarshalError{Type: reflect.TypeFor[int]()}
}

// TestUnmarshal_InvalidUnmarshalErrorFromDecoding checks that an
// *InvalidUnmarshalError from decoding into a valid target, which isn't
// about the target itself, doesn't hide a syntax error after the value, as
// in encoding/json (Go 1.27).
func TestUnmarshal_InvalidUnmarshalErrorFromDecoding(t *testing.T) {
	var it invalidTarget
	var typedNil any = (*int)(nil)
	for _, target := range []any{&it, &typedNil} {
		msg := fmt.Sprintf("into %T", target)
		var se *jsoncolor.SyntaxError
		require.ErrorAs(t, jsoncolor.Unmarshal([]byte(`1 x`), target), &se, msg)
	}

	// Without the syntax error, the method's error is returned.
	var ie *jsoncolor.InvalidUnmarshalError
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(`1`), &it), &ie)
}

// jsonByte and textByte are byte types with UnmarshalJSON and
// UnmarshalText. A slice of either still decodes from base64.
type (
	jsonByte byte
	textByte byte
)

func (b *jsonByte) UnmarshalJSON(p []byte) error { *b = jsonByte(len(p)); return nil }
func (b *textByte) UnmarshalText(p []byte) error { *b = textByte(len(p)); return nil }

// TestUnmarshal_Base64Error checks that a JSON string that isn't valid
// base64, decoded into a byte slice, fails with an *UnmarshalTypeError
// naming the slice's type and wrapping base64.CorruptInputError, as Go
// 1.27's encoding/json does (#90). jsoncolor used to return the
// CorruptInputError itself.
func TestUnmarshal_Base64Error(t *testing.T) {
	type named []byte
	for _, tc := range []struct {
		in  string
		v   any // pointer to the target
		typ reflect.Type
	}{
		{`"0"`, new([]byte), reflect.TypeFor[[]byte]()},
		{`"AQ="`, new([]byte), reflect.TypeFor[[]byte]()},
		{`"!!!!"`, new([]byte), reflect.TypeFor[[]byte]()},
		{`"AQ==x"`, &[]byte{9}, reflect.TypeFor[[]byte]()},
		{`"0"`, new(named), reflect.TypeFor[named]()},
		{`"0"`, new([]jsonByte), reflect.TypeFor[[]jsonByte]()},
		{`"0"`, new([]textByte), reflect.TypeFor[[]textByte]()},
		{`{"F":"0"}`, new(struct{ F []byte }), reflect.TypeFor[[]byte]()},
		{`{"F":"0"}`, new(struct{ F named }), reflect.TypeFor[named]()},
		{`["0"]`, new([][]byte), reflect.TypeFor[[]byte]()},
		{`{"a":"0"}`, new(map[string][]byte), reflect.TypeFor[[]byte]()},
	} {
		before := reflect.ValueOf(tc.v).Elem().Interface()
		err := jsoncolor.Unmarshal([]byte(tc.in), tc.v)
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, err, &te, tc.in)
		require.Equal(t, "string", te.Value, tc.in)
		require.Equal(t, tc.typ, te.Type, tc.in)
		var ce base64.CorruptInputError
		require.ErrorAs(t, err, &ce, tc.in)
		if tc.in[0] == '"' {
			require.Equal(t, before, reflect.ValueOf(tc.v).Elem().Interface(), tc.in)
		}
	}

	// A named byte slice's other errors name its type too.
	type named2 []byte
	var n named2
	var te *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(`1`), &n), &te)
	require.Equal(t, reflect.TypeFor[named2](), te.Type)
}
