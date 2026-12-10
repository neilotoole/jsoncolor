//go:build goexperiment.jsonv2

// These tests compare jsoncolor with encoding/json as of Go 1.27, whose
// behavior they pin; under GOEXPERIMENT=nojsonv2, encoding/json is the older
// implementation, and they are not built.

package jsoncolor_test

import (
	"bytes"
	"encoding"
	stdjson "encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"sync/atomic"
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

type mAppAndTextKey struct{ s string }

func (k mAppAndTextKey) AppendText(b []byte) ([]byte, error) { return append(b, "A:"+k.s...), nil }
func (k mAppAndTextKey) MarshalText() ([]byte, error)        { return []byte("T:" + k.s), nil }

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

// Methods that return errors.ErrUnsupported, which encoding/json replaces.
type (
	mUnsupText int
	mUnsupApp  int
	mUnsupJSON int
)

func (mUnsupText) MarshalText() ([]byte, error) {
	return nil, fmt.Errorf("x: %w", errors.ErrUnsupported)
}

func (mUnsupApp) AppendText(b []byte) ([]byte, error) { return b, errors.ErrUnsupported }

func (mUnsupJSON) MarshalJSON() ([]byte, error) { return nil, errors.ErrUnsupported }

// Pointer-receiver methods that fail, called on nil pointers held by
// marshaler interfaces.
type (
	mNilErrText struct{}
	mNilBadJSON struct{}
)

func (*mNilErrText) MarshalText() ([]byte, error) { return nil, errors.New("boom") }

func (*mNilBadJSON) MarshalJSON() ([]byte, error) { return []byte(`[1 2]`), nil }

type mEscApp int

func (mEscApp) AppendText(b []byte) ([]byte, error) { return append(b, "<a>&\xff\xfe\"\n "...), nil }

type mByteApp byte // byte kind: a slice of it encodes element-wise, not as base64

func (b mByteApp) AppendText(dst []byte) ([]byte, error) { return fmt.Appendf(dst, "b%d", b), nil }

type mWrapP struct{ P mAppP }

// Pointer and pointer-shaped keys, whose reflect.Value holds the key itself
// rather than its address.
type mPtrAppKey struct{ s string }

func (k *mPtrAppKey) AppendText(b []byte) ([]byte, error) { return append(b, "PA:"+k.s...), nil }

type mPtrIntAppKey int

func (k *mPtrIntAppKey) AppendText(b []byte) ([]byte, error) {
	return fmt.Appendf(b, "k%d", int(*k)), nil
}

type mPtrShapedKey struct{ p *string } // a single pointer field: pointer-shaped

func (k mPtrShapedKey) AppendText(b []byte) ([]byte, error) { return append(b, "S:"+*k.p...), nil }

// mCountKey counts its AppendText calls, which encoding/json makes once per
// key.
type mCountKey struct{ s string }

var mCountKeyCalls atomic.Int64

func (k mCountKey) AppendText(b []byte) ([]byte, error) {
	mCountKeyCalls.Add(1)
	return append(b, k.s...), nil
}

// mOnceErrKey fails its first AppendText call only.
type mOnceErrKey struct{ calls *int }

func (k mOnceErrKey) AppendText(b []byte) ([]byte, error) {
	*k.calls++
	if *k.calls == 1 {
		return nil, errors.New("first call fails")
	}
	return append(b, "ok"...), nil
}

// mNilApp handles a nil receiver, which encoding/json calls when a field of
// type encoding.TextAppender holds a nil *mNilApp.
type mNilApp struct{}

func (k *mNilApp) AppendText(b []byte) ([]byte, error) {
	if k == nil {
		return append(b, "nil receiver"...), nil
	}
	return append(b, "non-nil"...), nil
}

type mIntJSONKey int // MarshalJSON is never used for a key

func (mIntJSONKey) MarshalJSON() ([]byte, error) { return []byte(`"changed"`), nil }

type mIntErrJSONKey uint

func (mIntErrJSONKey) MarshalJSON() ([]byte, error) { return nil, errors.New("boom") }

type mTextInt int

func (mTextInt) MarshalText() ([]byte, error) { return []byte("text"), nil }

// mRawJ returns out from MarshalJSON, verbatim; "<nil>" returns nil.
type mRawJ struct{ out string }

func (r mRawJ) MarshalJSON() ([]byte, error) {
	if r.out == "<nil>" {
		return nil, nil
	}
	return []byte(r.out), nil
}

type mPtrJSON int

func (*mPtrJSON) MarshalJSON() ([]byte, error) { return []byte(`"pj"`), nil }

type mInnerPtrJSON struct{ F mPtrJSON }

// mHoldPtrJSONValText holds a field whose method depends on addressability.
type mHoldPtrJSONValText struct{ F mPtrJSONValText }

// methodCases returns the values TestMarshal_MethodsMatchStdlib encodes.
func methodCases() []struct {
	name string
	v    any
} {
	ptrAppP := mAppP(1)
	k17 := mPtrIntAppKey(17)
	strA := "a"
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

		// Review findings on #95.
		{"key/pointer_AppendText", map[*mPtrAppKey]int{{"a"}: 1, {"b"}: 2}},
		{"key/pointer_int_AppendText", map[*mPtrIntAppKey]int{&k17: 1}},
		{"key/pointer_nil_ptr_receiver", map[*mPtrIntAppKey]int{nil: 1}},
		{"key/pointer_nil_value_receiver", map[*mTextKey]int{nil: 1, {"x"}: 2}},
		{"key/pointer_value_receiver", map[*mTextKey]int{{"b"}: 1, {"a"}: 2}},
		{"key/pointer_shaped_struct", map[mPtrShapedKey]int{{&strA}: 1}},
		{"key/interface_holding_value", map[encoding.TextMarshaler]int{mTextKey{"a"}: 1}},
		{"key/interface_mixed_methods", map[encoding.TextMarshaler]int{mTextKey{"b"}: 1, mAppAndTextKey{"a"}: 2}},
		{"key/interface_holding_string_kind", map[encoding.TextAppender]int{mStrKeyApp("raw"): 1, mAppKey{"b"}: 2}},
		{"key/interface_holding_string_kind_sorted_by_name", map[encoding.TextAppender]int{mStrKeyApp("\xff"): 1, mStrKeyApp("😀"): 2}},
		{"key/int_MarshalJSON_not_called", map[mIntJSONKey]int{1: 1, 10: 2, 2: 3}},
		{"key/uint_MarshalJSON_error_not_called", map[mIntErrJSONKey]int{7: 1}},
		{"interface_field/dynamic_MarshalJSON_over_declared_AppendText", struct{ F encoding.TextAppender }{mJSONAndApp(1)}},
		{"interface_field/dynamic_unaddressable", struct{ F encoding.TextMarshaler }{mPtrJSONValText(1)}},
		{"interface_field/nil_pointer_calls_method", struct{ F encoding.TextAppender }{(*mNilApp)(nil)}},
		{"interface_field/nil", struct{ F encoding.TextAppender }{}},
		{"interface_field/nil_pointer_in_any", struct{ F any }{(*mNilApp)(nil)}},
		{"string_option/AppendText", struct {
			A mAppV `json:",string"`
		}{1}},
		{"string_option/MarshalJSON", struct {
			A mJSONAndApp `json:",string"`
		}{1}},
		{"string_option/MarshalText", struct {
			A mTextInt `json:",string"`
		}{1}},
		{"string_option/pointer_AppendText", struct {
			A *mAppV `json:",string"`
		}{new(mAppV)}},
		{"string_option/ptr_receiver_unaddressable", struct {
			A mAppP `json:",string"`
		}{1}},
		{"string_option/ptr_receiver_addressable", &struct {
			A mAppP `json:",string"`
		}{1}},
		{"MarshalJSON_output/nil", mRawJ{"<nil>"}},
		{"MarshalJSON_output/empty", mRawJ{""}},
		{"MarshalJSON_output/two_values", mRawJ{"{} {}"}},
		{"MarshalJSON_output/trailing_number", mRawJ{"1 2"}},
		{"MarshalJSON_output/surrounding_space", mRawJ{" 1 "}},
		{"MarshalJSON_output/inner_space", mRawJ{`{ "a" : [ 1 , 2 ] }`}},
		{"MarshalJSON_output/html", mRawJ{`"<&>"`}},
		{"MarshalJSON_output/tab_newline", mRawJ{"\t\"x\"\n"}},
		{"MarshalJSON_output/nested", struct{ A, B mRawJ }{mRawJ{" true "}, mRawJ{"[1 , 2]"}}},
		{"embedded_pointer/ptr_MarshalJSON", struct{ *mInnerPtrJSON }{&mInnerPtrJSON{}}},
		{"addressability/slice_then_value", struct {
			B []mWrapP
			A mWrapP
		}{B: []mWrapP{{}}, A: mWrapP{}}},
		{"addressability/value_then_slice", struct {
			A mWrapP
			B []mWrapP
		}{A: mWrapP{}, B: []mWrapP{{}}}},
		{"addressability/ptr_json_slice_then_value", struct {
			B []mHoldPtrJSONValText
			A mHoldPtrJSONValText
		}{B: []mHoldPtrJSONValText{{}}, A: mHoldPtrJSONValText{}}},
		{"ErrUnsupported/MarshalText", []mUnsupText{1}},
		{"ErrUnsupported/MarshalText_key", map[mUnsupText]int{1: 1}},
		{"ErrUnsupported/AppendText", mUnsupApp(1)},
		{"ErrUnsupported/AppendText_key", map[mUnsupApp]int{1: 1}},
		{"ErrUnsupported/MarshalJSON", []any{mUnsupJSON(1)}},
		{"nil_receiver/Marshaler_field_error", struct{ M stdjson.Marshaler }{(*mErrPtrJSON)(nil)}},
		{"nil_receiver/Marshaler_slice_error", []stdjson.Marshaler{(*mErrPtrJSON)(nil)}},
		{"nil_receiver/Marshaler_bad_output", struct{ M stdjson.Marshaler }{(*mNilBadJSON)(nil)}},
		{"nil_receiver/TextMarshaler_field_error", struct{ T encoding.TextMarshaler }{(*mNilErrText)(nil)}},
		{"nil_receiver/TextMarshaler_key_error", map[encoding.TextMarshaler]int{(*mNilErrText)(nil): 1}},
		{"MarshalJSON_output/invalid_nested", []any{1, mBadJSON(1)}},
		{"MarshalJSON_output/invalid_after_html", struct {
			A string
			B mRawJ
		}{"<&>", mRawJ{" [1 2]"}}},
		{"RawMessage/invalid_nested", map[string]any{"a": stdjson.RawMessage(`{"x" 1}`)}},
		{"Number/string_option", struct {
			N stdjson.Number  `json:",string"`
			P *stdjson.Number `json:",string"`
			Z stdjson.Number  `json:",string"`
			U *stdjson.Number `json:",string"`
		}{"12", &number, "", nil}},
		{"Number/invalid", []any{stdjson.Number("01")}},
		{"Number/invalid_hex_in_map", map[string]stdjson.Number{"a": "0x10"}},
		{"Number/invalid_space", stdjson.Number(" 1")},
		{"Number/invalid_word", &badNumber},
		{"Number/invalid_string_option", struct {
			N stdjson.Number `json:",string"`
		}{"01"}},
		{"Number/invalid_pointer_string_option", struct {
			N *stdjson.Number `json:",string"`
		}{&badNumber}},
	}
}

var (
	number    = stdjson.Number("-1.5e3")
	badNumber = stdjson.Number("abc")
)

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

			// The colored, indented path (encodeMap rather than
			// encodeMapFast), with the color codes stripped.
			want, wantErr = stdjson.MarshalIndent(tc.v, "", "  ")
			gotBuf.Reset()
			gotEnc = jsoncolor.NewEncoder(&gotBuf)
			gotEnc.SetColors(jsoncolor.DefaultColors())
			gotEnc.SetIndent("", "  ")
			gotErr = gotEnc.Encode(tc.v)
			got = bytes.TrimSuffix([]byte(methodANSI.ReplaceAllString(gotBuf.String(), "")), []byte("\n"))
			requireSameResult(t, want, wantErr, got, gotErr)
		})
	}
}

// requireSameUnsupportedValue requires got's Value to be want's: unset, or
// the same value, as far as its type and, for a pointer, map or slice, its
// address, and for a slice its length and capacity. For a cycle, it
// requires Value to be set, to the pointer, map or slice named in the
// message, as in Go 1.27.5's encoding/json (golang.org/issue/82079), which
// Go 1.27.0 to 1.27.4's default encoding/json leaves unset.
func requireSameUnsupportedValue(t *testing.T, want, got *stdjson.UnsupportedValueError) {
	t.Helper()
	if via, ok := strings.CutPrefix(got.Str, "encountered a cycle via "); ok {
		require.True(t, got.Value.IsValid(), "UnsupportedValueError.Value set for a cycle")
		require.Equal(t, via, got.Value.Type().String(), "UnsupportedValueError.Value's type")
		if !want.Value.IsValid() {
			return // Go 1.27.0 to 1.27.4.
		}
	}
	require.Equal(t, want.Value.IsValid(), got.Value.IsValid(), "UnsupportedValueError.Value set")
	if !want.Value.IsValid() {
		return
	}
	require.Equal(t, want.Value.Type(), got.Value.Type(), "UnsupportedValueError.Value's type")
	switch got.Value.Kind() { //nolint:exhaustive // only the kinds a cycle goes through
	case reflect.Pointer, reflect.Map, reflect.Slice:
		require.Equal(t, want.Value.UnsafePointer(), got.Value.UnsafePointer(), "UnsupportedValueError.Value")
		if got.Value.Kind() == reflect.Slice {
			require.Equal(t, want.Value.Len(), got.Value.Len(), "UnsupportedValueError.Value's length")
			require.Equal(t, want.Value.Cap(), got.Value.Cap(), "UnsupportedValueError.Value's capacity")
		}
	}
}

// methodANSI matches the ANSI color sequences the Encoder emits.
var methodANSI = regexp.MustCompile("\x1b\\[[0-9;]*m")

func requireSameResult(t *testing.T, want []byte, wantErr error, got []byte, gotErr error) {
	t.Helper()
	if wantErr != nil {
		require.Error(t, gotErr, "encoding/json returned: %v", wantErr)
		require.IsType(t, wantErr, gotErr)
		require.Equal(t, wantErr.Error(), gotErr.Error())

		// The fields the message does not show.
		var wantME, gotME *stdjson.MarshalerError
		if errorsAs(wantErr, &wantME) {
			require.True(t, errorsAs(gotErr, &gotME))
			require.Equal(t, wantME.Type, gotME.Type, "MarshalerError.Type")
		}
		var wantUV, gotUV *stdjson.UnsupportedValueError
		if errorsAs(wantErr, &wantUV) {
			require.True(t, errorsAs(gotErr, &gotUV))
			requireSameUnsupportedValue(t, wantUV, gotUV)
		}
		var wantSE, gotSE *stdjson.SyntaxError
		if errorsAs(wantErr, &wantSE) {
			require.True(t, errorsAs(gotErr, &gotSE), "got %T, want a *SyntaxError", gotErr)
			require.Equal(t, wantSE.Offset, gotSE.Offset, "SyntaxError.Offset")
		}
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

// TestMarshal_TextKeyMethodCalledOnce verifies that a text-method map key's
// method runs once per key, as in encoding/json, though the keys are sorted
// by the names it returns.
func TestMarshal_TextKeyMethodCalledOnce(t *testing.T) {
	m := map[mCountKey]int{{"c"}: 1, {"a"}: 2, {"b"}: 3}
	for _, sorted := range []bool{true, false} {
		mCountKeyCalls.Store(0)
		var buf bytes.Buffer
		enc := jsoncolor.NewEncoder(&buf)
		enc.SetSortMapKeys(sorted)
		require.NoError(t, enc.Encode(m))
		require.Equal(t, int64(len(m)), mCountKeyCalls.Load(), "sorted=%v", sorted)
	}
	got, err := jsoncolor.Marshal(m)
	require.NoError(t, err)
	require.Equal(t, `{"a":2,"b":3,"c":1}`, string(got))
}

// TestMarshal_TextKeyErrorReported verifies that an error from a key's
// AppendText is returned even when a second call would succeed: the method
// runs once per key, and its error is not dropped while sorting.
func TestMarshal_TextKeyErrorReported(t *testing.T) {
	_, wantErr := stdjson.Marshal(map[mOnceErrKey]int{{new(int)}: 1})
	require.Error(t, wantErr)
	for _, sorted := range []bool{true, false} {
		var buf bytes.Buffer
		enc := jsoncolor.NewEncoder(&buf)
		enc.SetSortMapKeys(sorted)
		err := enc.Encode(map[mOnceErrKey]int{{new(int)}: 1})
		requireSameResult(t, nil, wantErr, nil, err)
	}
}

// TestMarshal_NilInterfaceKey verifies that a nil key in a map whose key type
// is an interface is reported as encoding/json reports it, an
// *UnsupportedValueError with the same message, sorted or not, and is never
// written as a bare null.
func TestMarshal_NilInterfaceKey(t *testing.T) {
	m := map[encoding.TextAppender]int{nil: 1}
	_, wantErr := stdjson.Marshal(m)
	require.IsType(t, &stdjson.UnsupportedValueError{}, wantErr)

	for _, sorted := range []bool{true, false} {
		var buf bytes.Buffer
		enc := jsoncolor.NewEncoder(&buf)
		enc.SetSortMapKeys(sorted)
		err := enc.Encode(m)
		require.IsType(t, wantErr, err, "sorted=%v", sorted)
		require.Equal(t, wantErr.Error(), err.Error(), "sorted=%v", sorted)
		require.Empty(t, buf.String())
	}
}

// TestEncode_TextKeyColor verifies that keys written through AppendText or
// MarshalText are colored as keys, like every other key.
func TestEncode_TextKeyColor(t *testing.T) {
	clrs := jsoncolor.DefaultColors()
	for _, v := range []any{map[mAppKey]int{{"k"}: 1}, map[mTextKey]int{{"k"}: 1}, map[string]int{"k": 1}} {
		var buf bytes.Buffer
		enc := jsoncolor.NewEncoder(&buf)
		enc.SetColors(clrs)
		require.NoError(t, enc.Encode(v))
		require.Contains(t, buf.String(), string(clrs.Key)+`"k"`+"\x1b[0m")
	}
}

// Types for TestUnmarshal_MethodsMatchStdlib.
type (
	uStrUnText string // string kind with UnmarshalText: decoded through it
	uIntUnText int
)

func (s *uStrUnText) UnmarshalText(b []byte) error { *s = uStrUnText("U:" + string(b)); return nil }

func (s *uIntUnText) UnmarshalText(b []byte) error { *s = uIntUnText(len(b)); return nil }

// TestUnmarshal_MethodsMatchStdlib verifies decoding cases that the encoder
// changes touched: map keys whose type has only MarshalText (which once
// panicked), string-kind keys with UnmarshalText, and the string option on a
// type with UnmarshalText.
func TestUnmarshal_MethodsMatchStdlib(t *testing.T) {
	t.Run("key/string_kind_MarshalText_only", func(t *testing.T) {
		var want, got map[mStrKeyText]int
		require.NoError(t, stdjson.Unmarshal([]byte(`{"a":1}`), &want))
		require.NoError(t, jsoncolor.Unmarshal([]byte(`{"a":1}`), &got))
		require.Equal(t, want, got)
	})
	t.Run("key/string_kind_UnmarshalText", func(t *testing.T) {
		var want, got map[uStrUnText]int
		require.NoError(t, stdjson.Unmarshal([]byte(`{"a":1}`), &want))
		require.NoError(t, jsoncolor.Unmarshal([]byte(`{"a":1}`), &got))
		require.Equal(t, want, got)
	})
	t.Run("key/struct_MarshalText_only", func(t *testing.T) {
		// A key type with MarshalText but no UnmarshalText can't be
		// decoded: the *UnmarshalTypeError encoding/json returns. It
		// once panicked.
		var want, got map[mTextKey]int
		wantErr := stdjson.Unmarshal([]byte(`{"a":1}`), &want)
		gotErr := jsoncolor.Unmarshal([]byte(`{"a":1}`), &got)
		require.Equal(t, want, got)
		var wantTE, gotTE *stdjson.UnmarshalTypeError
		require.ErrorAs(t, wantErr, &wantTE)
		require.ErrorAs(t, gotErr, &gotTE)
		require.Equal(t, *wantTE, *gotTE)
	})
	t.Run("string_option/UnmarshalText", func(t *testing.T) {
		var want, got struct {
			A uIntUnText `json:",string"`
		}
		require.NoError(t, stdjson.Unmarshal([]byte(`{"A":"abc"}`), &want))
		require.NoError(t, jsoncolor.Unmarshal([]byte(`{"A":"abc"}`), &got))
		require.Equal(t, want, got)
	})
}

// BenchmarkEncodeMapKeys measures sorted map encoding by key kind: plain
// strings, integers, and keys written through MarshalText and AppendText.
func BenchmarkEncodeMapKeys(b *testing.B) {
	const n = 64
	strs := make(map[string]int, n)
	ints := make(map[int]int, n)
	texts := make(map[mTextKey]int, n)
	apps := make(map[mAppKey]int, n)
	for i := range n {
		s := fmt.Sprintf("key%03d", i)
		strs[s], ints[i*7919], texts[mTextKey{s}], apps[mAppKey{s}] = i, i, i, i
	}
	inputs := []struct {
		name string
		v    any
	}{{"string", strs}, {"int", ints}, {"MarshalText", texts}, {"AppendText", apps}}
	for _, in := range inputs {
		b.Run(in.name, func(b *testing.B) {
			b.ReportAllocs()
			buf := make([]byte, 0, 4096)
			for b.Loop() {
				var err error
				buf, err = jsoncolor.Append(buf[:0], in.v, jsoncolor.SortMapKeys, nil, nil)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkEncodeMarshalJSON measures values encoded through MarshalJSON,
// whose output is validated and rewritten.
func BenchmarkEncodeMarshalJSON(b *testing.B) {
	v := make([]mRawJ, 16)
	for i := range v {
		v[i] = mRawJ{`{"name":"value","list":[1,2,3],"nested":{"ok":true}}`}
	}
	b.ReportAllocs()
	buf := make([]byte, 0, 4096)
	for b.Loop() {
		var err error
		buf, err = jsoncolor.Append(buf[:0], v, 0, nil, nil)
		if err != nil {
			b.Fatal(err)
		}
	}
}
