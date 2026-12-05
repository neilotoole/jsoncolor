package jsoncolor_test

// These tests pin errors whose messages jsoncolor keeps the same with
// GOEXPERIMENT=nojsonv2, where encoding/json's differ (#98). They do not
// compare against encoding/json, so they run in both modes.

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// xMarshaled's MarshalJSON returns the string as its output.
type xMarshaled string

func (m xMarshaled) MarshalJSON() ([]byte, error) { return []byte(m), nil }

// Marshaling methods that return errors.ErrUnsupported.
type (
	xUnsupJSON int
	xUnsupText int
	xUnsupApp  int
)

func (xUnsupJSON) MarshalJSON() ([]byte, error)       { return nil, errors.ErrUnsupported }
func (xUnsupText) MarshalText() ([]byte, error)       { return nil, errors.ErrUnsupported }
func (xUnsupApp) AppendText(b []byte) ([]byte, error) { return b, errors.ErrUnsupported }

// TestMarshal_ExperimentIndependentErrors verifies that an invalid Number
// and errors.ErrUnsupported from a marshaling method fail with Go 1.27's
// default encoding/json errors, whatever the jsonv2 experiment setting.
func TestMarshal_ExperimentIndependentErrors(t *testing.T) {
	testCases := []struct {
		name string
		v    any
		want string
	}{
		{
			"Number", jsoncolor.Number("1x"),
			`json: error calling MarshalJSONTo for type *json.Number: cannot parse "1x" as JSON number: invalid syntax`,
		},
		{
			"Number/string", struct {
				N jsoncolor.Number `json:",string"`
			}{"1x"},
			`json: error calling MarshalJSONTo for type *json.Number: cannot parse "\"1x\"" as JSON number: invalid syntax`,
		},
		{
			"ErrUnsupported/MarshalJSON", xUnsupJSON(1),
			"json: error calling MarshalJSON for type *jsoncolor_test.xUnsupJSON: MarshalJSON method may not return errors.ErrUnsupported",
		},
		{
			"ErrUnsupported/MarshalText", xUnsupText(1),
			"json: error calling MarshalText for type *jsoncolor_test.xUnsupText: MarshalText method may not return errors.ErrUnsupported",
		},
		{
			"ErrUnsupported/AppendText", xUnsupApp(1),
			"json: error calling AppendText for type *jsoncolor_test.xUnsupApp: AppendText method may not return errors.ErrUnsupported",
		},
		{
			"ErrUnsupported/AppendText_key", map[xUnsupApp]int{1: 1},
			"json: error calling AppendText for type *jsoncolor_test.xUnsupApp: AppendText method may not return errors.ErrUnsupported",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := jsoncolor.Marshal(tc.v)
			require.EqualError(t, err, tc.want)
			var me *jsoncolor.MarshalerError
			require.ErrorAs(t, err, &me)
			require.NotErrorIs(t, err, errors.ErrUnsupported)
		})
	}
}

// TestMarshal_ExperimentIndependentSyntaxErrors verifies that invalid
// MarshalJSON output and RawMessage values fail with Go 1.27's default
// encoding/json *SyntaxError message and offset, whatever the jsonv2
// experiment setting. (The *MarshalerError around it names the type, which
// for RawMessage is *jsontext.Value only with the experiment.)
func TestMarshal_ExperimentIndependentSyntaxErrors(t *testing.T) {
	testCases := []struct {
		v       any
		wantMsg string
		wantOff int64
	}{
		{xMarshaled(`[ 1 2 ]`), "invalid character '2' after array value", 5},
		{[]any{1, xMarshaled(`{"a" 1}`)}, "invalid character '1' after object key", 9},
		{map[string]any{"k": xMarshaled("tru")}, "unexpected end of JSON input", 8},
		{jsoncolor.RawMessage(`[1,]`), "invalid character ']' looking for beginning of value", 4},
		{struct{ R jsoncolor.RawMessage }{jsoncolor.RawMessage(`"\x"`)}, "invalid escape sequence `\\x` in string", 8},
		{xMarshaled("\"a\x01\""), `invalid character '\x01' in string`, 3},
		{xMarshaled(`-`), "unexpected end of JSON input", 0},
		{xMarshaled(`1 2`), "invalid character '2' after top-level value", 3},
		// The bracket that would be too deep is itself invalid where it is.
		{xMarshaled(strings.Repeat("[", 10000) + "n[" + strings.Repeat("]", 10001)), "invalid character '[' in literal null (expecting 'u')", 10002},
		{xMarshaled(strings.Repeat("[", 10000) + "1["), "invalid character '[' after array value", 10002},
	}
	for _, tc := range testCases {
		_, err := jsoncolor.Marshal(tc.v)
		var me *jsoncolor.MarshalerError
		require.ErrorAs(t, err, &me, "%#v", tc.v)
		var se *jsoncolor.SyntaxError
		require.ErrorAs(t, err, &se, "%#v", tc.v)
		require.Equal(t, tc.wantMsg, se.Error(), "%#v", tc.v)
		require.Equal(t, tc.wantOff, se.Offset, "%#v", tc.v)
	}
}
