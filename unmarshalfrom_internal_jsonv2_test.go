//go:build goexperiment.jsonv2

package jsoncolor

import (
	stdjson "encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestUnmarshalerFromOptions checks that the options recorded for an
// UnmarshalJSONFrom method still have what is expected of them, which
// depends on what encoding/json passes a method: encoding/json's own
// legacy semantics, and UseNumber, DisallowUnknownFields and the string
// option where they apply. A later Go could change these; this test, and
// TestUnmarshal_UnmarshalJSONFromMatchesStdlib, would show it.
func TestUnmarshalerFromOptions(t *testing.T) {
	for i := range 8 {
		var flags ParseFlags
		if i&1 != 0 {
			flags |= UseNumber
		}
		if i&2 != 0 {
			flags |= DisallowUnknownFields
		}
		stringTag := i&4 != 0
		opts := unmarshalerFromOptions(flags, stringTag)
		require.NotNil(t, opts, i)

		legacy, _ := jsonv2.GetOption(opts, stdjson.ReportErrorsWithLegacySemantics)
		require.True(t, legacy, i)
		reject, _ := jsonv2.GetOption(opts, jsonv2.RejectUnknownMembers)
		require.Equal(t, i&2 != 0, reject, i)
		stringify, _ := jsonv2.GetOption(opts, jsonv2.StringifyNumbers)
		require.Equal(t, stringTag, stringify, i)

		// UseNumber has no exported option: what it does is checked.
		var v any
		require.NoError(t, jsonv2.UnmarshalDecode(jsontext.NewDecoder(strings.NewReader("1.5"), opts), &v), i)
		if i&1 != 0 {
			require.Equal(t, stdjson.Number("1.5"), v, i)
		} else {
			require.Equal(t, 1.5, v, i)
		}
	}
}

// TestLegacyUnmarshalError checks that legacyUnmarshalError still converts
// json/v2's errors as encoding/json does, through behavior Go doesn't
// document, and returns any other error as it is.
func TestLegacyUnmarshalError(t *testing.T) {
	opts := unmarshalerFromOptions(0, false)
	var n int

	semantic := &jsonv2.SemanticError{JSONKind: '"', GoType: reflect.TypeFor[int]()}
	var ute *UnmarshalTypeError
	require.ErrorAs(t, legacyUnmarshalError(&n, semantic, opts), &ute)
	require.Equal(t, reflect.TypeFor[int](), ute.Type)
	require.Equal(t, "string", ute.Value)

	syntactic := &jsontext.SyntacticError{Err: io.ErrUnexpectedEOF}
	var se *SyntaxError
	require.ErrorAs(t, legacyUnmarshalError(&n, syntactic, opts), &se)

	unknown := jsonv2.Unmarshal([]byte(`{"unexpected":1}`), &struct{}{}, jsonv2.RejectUnknownMembers(true))
	require.IsType(t, &jsonv2.SemanticError{}, unknown)
	require.EqualError(t, legacyUnmarshalError(&n, unknown, opts), `json: unknown field "unexpected"`)

	nilDest := jsonv2.Unmarshal([]byte(`0`), nil)
	require.IsType(t, &jsonv2.SemanticError{}, nilDest)
	var iue *InvalidUnmarshalError
	require.ErrorAs(t, legacyUnmarshalError(&n, nilDest, opts), &iue)

	other := errors.New("other")
	require.Same(t, other, legacyUnmarshalError(&n, other, opts))
}
