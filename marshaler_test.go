package jsoncolor_test

import (
	"bytes"
	stdjson "encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// Types for TestMarshal_MethodsMatchStdlib. Each isolates one rule of how
// encoding/json (Go 1.27) picks and calls marshaling methods.

type mAppV int // value-receiver AppendText

func (mAppV) AppendText(b []byte) ([]byte, error) { return append(b, "appV"...), nil }

type mAppP int // pointer-receiver AppendText

func (*mAppP) AppendText(b []byte) ([]byte, error) { return append(b, "appP"...), nil }

type mAppAndText int // AppendText outranks MarshalText

func (mAppAndText) AppendText(b []byte) ([]byte, error) { return append(b, "append"...), nil }
func (mAppAndText) MarshalText() ([]byte, error)        { return []byte("text"), nil }

type mJSONAndApp int // MarshalJSON outranks AppendText

func (mJSONAndApp) MarshalJSON() ([]byte, error)        { return []byte(`"json"`), nil }
func (mJSONAndApp) AppendText(b []byte) ([]byte, error) { return append(b, "append"...), nil }

type mPtrJSONValText int // pointer MarshalJSON outranks value MarshalText when addressable

func (*mPtrJSONValText) MarshalJSON() ([]byte, error) { return []byte(`"ptrjson"`), nil }
func (mPtrJSONValText) MarshalText() ([]byte, error)  { return []byte("valtext"), nil }

type mStrKeyText string // string kind: text methods are not used for keys

func (s mStrKeyText) MarshalText() ([]byte, error) { return []byte("T:" + string(s)), nil }

type mStrKeyApp string

func (s mStrKeyApp) AppendText(b []byte) ([]byte, error) { return append(b, "A:"+string(s)...), nil }

type mStrKeyUnmarshal string // string kind with only a pointer UnmarshalText

func (s *mStrKeyUnmarshal) UnmarshalText(b []byte) error { *s = mStrKeyUnmarshal(b); return nil }

type mTextKey struct{ s string }

func (k mTextKey) MarshalText() ([]byte, error) { return []byte(k.s), nil }

type mAppKey struct{ s string }

func (k mAppKey) AppendText(b []byte) ([]byte, error) { return append(b, k.s...), nil }

type mErrTextKey struct{ s string }

func (mErrTextKey) MarshalText() ([]byte, error) { return nil, errors.New("boom") }

type mIntAppKey int

func (k mIntAppKey) AppendText(b []byte) ([]byte, error) { return fmt.Appendf(b, "k%d", int(k)), nil }

type mErrText int

func (mErrText) MarshalText() ([]byte, error) { return nil, errors.New("boom") }

type mErrApp int

func (mErrApp) AppendText(b []byte) ([]byte, error) { return b, errors.New("boom") }

type mErrJSON int

func (mErrJSON) MarshalJSON() ([]byte, error) { return nil, errors.New("boom") }

type mErrPtrJSON int

func (*mErrPtrJSON) MarshalJSON() ([]byte, error) { return nil, errors.New("boom") }

type mBadJSON int

func (mBadJSON) MarshalJSON() ([]byte, error) { return []byte(`{bad`), nil }

type mEscApp int

func (mEscApp) AppendText(b []byte) ([]byte, error) { return append(b, "<a>&\xff\xfe\"\n "...), nil }

type mByteApp byte // byte kind: a slice of it encodes element-wise, not as base64

func (b mByteApp) AppendText(dst []byte) ([]byte, error) { return fmt.Appendf(dst, "b%d", b), nil }

type mWrapP struct{ P mAppP }

// methodCases returns the values TestMarshal_MethodsMatchStdlib encodes.
func methodCases() []struct {
	name string
	v    any
} {
	ptrAppP := mAppP(1)
	return []struct {
		name string
		v    any
	}{
		{"AppendText/value", mAppV(1)},
		{"AppendText/ptr_receiver_unaddressable", mAppP(1)},
		{"AppendText/ptr_receiver_via_pointer", &ptrAppP},
		{"AppendText/ptr_receiver_addressable_field", &mWrapP{}},
		{"AppendText/ptr_receiver_unaddressable_field", mWrapP{}},
		{"AppendText/nil_pointer", (*mAppV)(nil)},
		{"AppendText/slice", []mAppV{1, 2}},
		{"AppendText/interface_field", struct{ F any }{mAppV(1)}},
		{"AppendText/escaping", mEscApp(1)},
		{"AppendText/byte_kind_slice", []mByteApp{1, 2}},
		{"precedence/AppendText_over_MarshalText", mAppAndText(1)},
		{"precedence/MarshalJSON_over_AppendText", mJSONAndApp(1)},
		{"precedence/ptr_MarshalJSON_addressable", &struct{ F mPtrJSONValText }{}},
		{"precedence/ptr_MarshalJSON_unaddressable", struct{ F mPtrJSONValText }{}},
		{"key/AppendText", map[mAppV]int{1: 1}},
		{"key/int_kind_AppendText_sorted_by_name", map[mIntAppKey]int{10: 1, 9: 2, 100: 3}},
		{"key/string_kind_MarshalText_not_called", map[mStrKeyText]int{"x": 1, "a": 2}},
		{"key/string_kind_AppendText_not_called", map[mStrKeyApp]int{"x": 1}},
		{"key/string_kind_with_methods_sorted_by_name", map[mStrKeyText]int{"\xff": 1, "😀": 2, "b": 3}},
		{"key/string_kind_unmarshal_only_sorted_by_name", map[mStrKeyUnmarshal]int{"\xff": 1, "😀": 2}},
		{"key/plain_string_sorted_raw", map[string]int{"\xff": 1, "😀": 2, "b": 3}},
		{"key/MarshalText_sorted_by_name", map[mTextKey]int{{"\xff"}: 1, {"😀"}: 2, {"b"}: 3}},
		{"key/AppendText_sorted_by_name", map[mAppKey]int{{"\xff"}: 1, {"😀"}: 2, {"b"}: 3}},
		{"key/MarshalText_each_invalid_byte", map[mTextKey]int{{"a\xff\xfe"}: 1, {"a\xef\xbf\xbd"}: 2}},
		{"error/MarshalText", mErrText(1)},
		{"error/AppendText", mErrApp(1)},
		{"error/MarshalJSON", mErrJSON(1)},
		{"error/ptr_MarshalJSON_addressable", &struct{ F mErrPtrJSON }{}},
		{"error/MarshalJSON_invalid_output", mBadJSON(1)},
		{"error/MarshalText_key", map[mErrTextKey]int{{"a"}: 1}},
		{"error/MarshalText_in_slice", []mErrText{1}},
	}
}

// TestMarshal_MethodsMatchStdlib verifies that values with marshaling methods
// (MarshalJSON, AppendText, MarshalText), including as map keys, encode as
// encoding/json encodes them: the same bytes, or an error of the same type
// with the same message. Marshal escapes HTML; the Encoder case does not.
func TestMarshal_MethodsMatchStdlib(t *testing.T) {
	for _, tc := range methodCases() {
		t.Run(tc.name, func(t *testing.T) {
			want, wantErr := stdjson.Marshal(tc.v)
			got, gotErr := jsoncolor.Marshal(tc.v)
			requireSameResult(t, want, wantErr, got, gotErr)

			var wantBuf, gotBuf bytes.Buffer
			wantEnc := stdjson.NewEncoder(&wantBuf)
			wantEnc.SetEscapeHTML(false)
			gotEnc := jsoncolor.NewEncoder(&gotBuf)
			gotEnc.SetEscapeHTML(false)
			wantErr = wantEnc.Encode(tc.v)
			gotErr = gotEnc.Encode(tc.v)
			requireSameResult(t, wantBuf.Bytes(), wantErr, gotBuf.Bytes(), gotErr)
		})
	}
}

func requireSameResult(t *testing.T, want []byte, wantErr error, got []byte, gotErr error) {
	t.Helper()
	if wantErr != nil {
		require.Error(t, gotErr, "encoding/json returned: %v", wantErr)
		require.IsType(t, wantErr, gotErr)
		require.Equal(t, wantErr.Error(), gotErr.Error())
		return
	}
	require.NoError(t, gotErr)
	require.Equal(t, string(want), string(got))
}

// TestMarshal_MethodErrorsUnwrap verifies that errors from marshaling methods
// are *MarshalerError values that unwrap to the method's own error.
func TestMarshal_MethodErrorsUnwrap(t *testing.T) {
	for _, v := range []any{mErrText(1), mErrApp(1), mErrJSON(1)} {
		_, err := jsoncolor.Marshal(v)
		var me *jsoncolor.MarshalerError
		require.ErrorAs(t, err, &me)
		require.EqualError(t, errors.Unwrap(err), "boom")
	}
}

// TestEncode_TextAppenderColor verifies that AppendText output is colored like
// MarshalText output.
func TestEncode_TextAppenderColor(t *testing.T) {
	clrs := jsoncolor.DefaultColors()
	for _, v := range []any{mAppV(1), mAppAndText(1)} {
		var buf bytes.Buffer
		enc := jsoncolor.NewEncoder(&buf)
		enc.SetColors(clrs)
		require.NoError(t, enc.Encode(v))

		text, err := v.(interface{ AppendText([]byte) ([]byte, error) }).AppendText(nil)
		require.NoError(t, err)
		want := string(clrs.TextMarshaler) + `"` + string(text) + `"` + "\x1b[0m\n"
		require.Equal(t, want, buf.String())
	}
}
