//go:build goexperiment.jsonv2

// These tests compare jsoncolor with encoding/json as of Go 1.27, whose
// behavior they pin; under GOEXPERIMENT=nojsonv2, encoding/json is the older
// implementation, and they are not built.

package jsoncolor_test

import (
	"bytes"
	"encoding"
	stdjson "encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"
	"unsafe"

	"github.com/neilotoole/jsoncolor"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

// Types with json/v2's MarshalJSONTo, which encoding/json in Go 1.27 ranks
// above every other method for values, and never uses for map keys.
type (
	mTo       int
	mToErr    int
	mToPtr    int
	mToStrKey string
	mToIntKey int
	mToHTML   int
)

func (mTo) MarshalJSONTo(e *jsontext.Encoder) error { return e.WriteToken(jsontext.String("to")) }
func (mTo) MarshalJSON() ([]byte, error)            { return []byte(`"json"`), nil }
func (mTo) MarshalText() ([]byte, error)            { return []byte("text"), nil }

func (mToErr) MarshalJSONTo(*jsontext.Encoder) error { return errors.New("boom") }

func (*mToPtr) MarshalJSONTo(e *jsontext.Encoder) error {
	return e.WriteValue(jsontext.Value(`{"ptr" : [1, 2]}`))
}

func (mToStrKey) MarshalJSONTo(e *jsontext.Encoder) error { return e.WriteToken(jsontext.String("tk")) }

func (mToIntKey) MarshalJSONTo(e *jsontext.Encoder) error {
	return e.WriteToken(jsontext.String("tik"))
}

func (mToHTML) MarshalJSONTo(e *jsontext.Encoder) error { return e.WriteToken(jsontext.String("<&>")) }

// mToOpts writes the encoder options it sees, which encoding/json sets from
// its configuration.
type mToOpts int

func (mToOpts) MarshalJSONTo(e *jsontext.Encoder) error {
	html, _ := jsonv2.GetOption(e.Options(), jsontext.EscapeForHTML)
	multiline, _ := jsonv2.GetOption(e.Options(), jsontext.Multiline)
	return e.WriteToken(jsontext.String("html=" + strconv.FormatBool(html) + " multiline=" + strconv.FormatBool(multiline)))
}

// mToNil handles a nil receiver, which encoding/json calls when a field of
// type jsonv2.MarshalerTo holds a nil *mToNil.
type mToNil struct{}

func (k *mToNil) MarshalJSONTo(e *jsontext.Encoder) error {
	if k == nil {
		return e.WriteToken(jsontext.String("nil-method"))
	}
	return e.WriteToken(jsontext.String("non-nil"))
}

// uFromInt has only json/v2's UnmarshalJSONFrom, which parses a JSON
// string holding an integer.
type uFromInt int

func (u *uFromInt) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	tok, err := d.ReadToken()
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(tok.String())
	*u = uFromInt(n)
	return err
}

// TestMarshal_MarshalJSONToMatchesStdlib verifies MarshalJSONTo handling
// against encoding/json, via Marshal and via an Encoder without HTML
// escaping.
// mToObj writes an object holding an array, so that its output is indented.
type mToObj struct{}

func (mToObj) MarshalJSONTo(e *jsontext.Encoder) error {
	return e.WriteValue(jsontext.Value(`{"a":[1,"<b>"],"c":{}}`))
}

// mToValue writes itself as a JSON value.
type mToValue string

func (m mToValue) MarshalJSONTo(e *jsontext.Encoder) error { return e.WriteValue(jsontext.Value(m)) }

// mToDeep writes n nested arrays.
type mToDeep int

func (d mToDeep) MarshalJSONTo(e *jsontext.Encoder) error {
	for i := 0; i < int(d); i++ {
		if err := e.WriteToken(jsontext.BeginArray); err != nil {
			return err
		}
	}
	for i := 0; i < int(d); i++ {
		if err := e.WriteToken(jsontext.EndArray); err != nil {
			return err
		}
	}
	return nil
}

type mToStringTag[T any] struct{ Value T }

func (m mToStringTag[T]) MarshalJSONTo(enc *jsontext.Encoder) error {
	return jsonv2.MarshalEncode(enc, m.Value)
}

type mToStringTagPtr int

func (m *mToStringTagPtr) MarshalJSONTo(enc *jsontext.Encoder) error {
	return jsonv2.MarshalEncode(enc, int(*m)+1)
}

type mToStringTagDecline int

func (mToStringTagDecline) MarshalJSONTo(*jsontext.Encoder) error {
	return errors.ErrUnsupported
}

type mToStringTagOptions struct{}

func (mToStringTagOptions) MarshalJSONTo(enc *jsontext.Encoder) error {
	stringify, present := jsonv2.GetOption(enc.Options(), jsonv2.StringifyNumbers)
	return enc.WriteToken(jsontext.String(fmt.Sprintf("%t/%t", stringify, present)))
}

func stringTaggedField[T any](v T) struct {
	F T `json:",string"`
} {
	return struct {
		F T `json:",string"`
	}{F: v}
}

func TestMarshal_MarshalJSONToStringOption(t *testing.T) {
	type Embedded struct {
		F mToStringTag[int] `json:",string"`
	}
	n := mToStringTag[int]{5}
	ptrReceiver := stringTaggedField(mToStringTagPtr(5))
	type NamedPointer *mToStringTag[int]
	cases := []struct {
		name string
		v    any
	}{
		{"int", stringTaggedField(n)},
		{"bool", stringTaggedField(mToStringTag[bool]{true})},
		{"float", stringTaggedField(mToStringTag[float64]{1.5})},
		{"string", stringTaggedField(mToStringTag[string]{"s<&>"})},
		{"duration", stringTaggedField(mToStringTag[time.Duration]{time.Second})},
		{"pointer", stringTaggedField(&n)},
		{"named-pointer", stringTaggedField(NamedPointer(&n))},
		{"nil-pointer", stringTaggedField((*mToStringTag[int])(nil))},
		{"pointer-receiver", &ptrReceiver},
		{"unaddressable-pointer-receiver", ptrReceiver},
		{"decline", stringTaggedField(mToStringTagDecline(5))},
		{"struct", stringTaggedField(mToStringTag[struct{ N int }]{struct{ N int }{5}})},
		{"slice", stringTaggedField(mToStringTag[[]int]{[]int{5}})},
		{"embedded", struct{ Embedded }{Embedded{F: n}}},
		{"embedded-pointer", struct{ *Embedded }{&Embedded{F: n}}},
		{"options", stringTaggedField(mToStringTagOptions{})},
		{"raw-token", stringTaggedField(mToValue("5"))},
		{"json-method", stringTaggedField(stdjson.RawMessage("5"))},
		{"text-method", stringTaggedField(mTextInt(5))},
		{"untagged", struct{ F mToStringTag[int] }{F: n}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want, err := stdjson.Marshal(tc.v)
			require.NoError(t, err)
			got, err := jsoncolor.Marshal(tc.v)
			require.NoError(t, err)
			require.Equal(t, string(want), string(got))

			var wantBuf, gotBuf bytes.Buffer
			wantEnc := stdjson.NewEncoder(&wantBuf)
			wantEnc.SetEscapeHTML(false)
			wantEnc.SetIndent("", "  ")
			require.NoError(t, wantEnc.Encode(tc.v))
			gotEnc := jsoncolor.NewEncoder(&gotBuf)
			gotEnc.SetEscapeHTML(false)
			gotEnc.SetIndent("", "  ")
			gotEnc.SetColors(jsoncolor.DefaultColors())
			require.NoError(t, gotEnc.Encode(tc.v))
			require.Equal(t, wantBuf.String(), methodANSI.ReplaceAllString(gotBuf.String(), ""))
		})
	}

	var buf bytes.Buffer
	enc := jsoncolor.NewEncoder(&buf)
	colors := jsoncolor.DefaultColors()
	enc.SetColors(colors)
	require.NoError(t, enc.Encode(stringTaggedField(n)))
	require.Contains(t, buf.String(), string(colors.String)+`"5"`+"\x1b[0m")
}

type uFromStringTag struct{ N int }

func (u *uFromStringTag) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	return jsonv2.UnmarshalDecode(dec, &u.N)
}

func TestUnmarshal_UnmarshalJSONFromStringOptionErrors(t *testing.T) {
	type tagged struct {
		F uFromStringTag `json:",string"`
	}
	compare := func(t *testing.T, input string, want, got any) {
		t.Helper()
		wantErr := stdjson.Unmarshal([]byte(input), want)
		gotErr := jsoncolor.Unmarshal([]byte(input), got)
		require.Equal(t, want, got)
		if wantErr == nil {
			require.NoError(t, gotErr)
			return
		}
		var wantType, gotType *stdjson.UnmarshalTypeError
		require.ErrorAs(t, wantErr, &wantType)
		require.ErrorAs(t, gotErr, &gotType)
		require.Equal(t, wantType, gotType)
		require.EqualError(t, gotErr, wantErr.Error())
	}
	for _, value := range []string{`"5"`, `5`, `"x"`} {
		t.Run(value, func(t *testing.T) {
			var want, got tagged
			compare(t, `{"F":`+value+`}`, &want, &got)

			// Mix tagged and untagged calls on the same decoder. An error
			// from the tagged field carries the input's path and offset.
			type mixed struct {
				Before uFromStringTag
				Tagged *uFromStringTag `json:"a/b~c,string"`
				After  uFromStringTag
			}
			var wantMixed, gotMixed []mixed
			compare(t, " \n"+`[{"Before":1,"a/b~c" : `+value+`,"After":2}]`, &wantMixed, &gotMixed)

			t.Run("interface", func(t *testing.T) {
				var want, got any = new(tagged), new(tagged)
				compare(t, `{"F":`+value+`}`, &want, &got)
			})
			t.Run("nested-interface", func(t *testing.T) {
				type holder struct{ V any }
				want := holder{V: new(tagged)}
				got := holder{V: new(tagged)}
				compare(t, " \n"+`{"V":{"F":`+value+`}}`, &want, &got)
			})
		})
	}
	var want, got struct{ F uFromStringTag }
	compare(t, `{"F":"x"}`, &want, &got)
}

func TestMarshal_MarshalJSONToMatchesStdlib(t *testing.T) {
	cases := []struct {
		name string
		v    any
	}{
		{"precedence", mTo(1)},
		{"error", mToErr(1)},
		{"nil_pointer", struct{ P *mTo }{}},
		{"ptr_receiver_addressable", &struct{ P mToPtr }{}},
		{"ptr_receiver_unaddressable", struct{ P mToPtr }{}},
		{"slice", []mTo{1, 2}},
		{"interface_field", struct{ F any }{mTo(1)}},
		{"html", mToHTML(1)},
		{"key/string_kind_sorted_by_name", map[mToStrKey]int{"a": 1, "\xff": 2, "😀": 3}},
		{"key/int_kind_not_called", map[mToIntKey]int{1: 1}},
		{"options", mToOpts(1)},
		{"options_in_struct", struct{ A, B mToOpts }{}},
		{"interface_field/nil_pointer_calls_method", struct{ A jsonv2.MarshalerTo }{(*mToNil)(nil)}},
		{"interface_field/non_nil", struct{ A jsonv2.MarshalerTo }{&mToNil{}}},
		{"object", mToObj{}},
		{"object_in_struct", struct{ A, B mToObj }{}},
	}
	for _, tc := range cases {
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

			want, wantErr = stdjson.MarshalIndent(tc.v, "", "  ")
			got, gotErr = jsoncolor.MarshalIndent(tc.v, "", "  ")
			requireSameResult(t, want, wantErr, got, gotErr)

			// A prefix and indent that are not whitespace: the method's
			// output must be indented once, by jsoncolor, not also by the
			// encoder that runs the method.
			want, wantErr = stdjson.MarshalIndent(tc.v, ">>", "--")
			got, gotErr = jsoncolor.MarshalIndent(tc.v, ">>", "--")
			requireSameResult(t, want, wantErr, got, gotErr)

			wantBuf.Reset()
			gotBuf.Reset()
			wantEnc = stdjson.NewEncoder(&wantBuf)
			wantEnc.SetIndent(">>", "--")
			gotEnc = jsoncolor.NewEncoder(&gotBuf)
			gotEnc.SetIndent(">>", "--")
			wantErr = wantEnc.Encode(tc.v)
			gotErr = gotEnc.Encode(tc.v)
			requireSameResult(t, wantBuf.Bytes(), wantErr, gotBuf.Bytes(), gotErr)
		})
	}
}

// TestMarshal_MarshalJSONToDepthMatchesStdlib verifies that MarshalJSONTo
// output that, with the containers around it, nests more than 10000 deep
// fails as it does in encoding/json.
func TestMarshal_MarshalJSONToDepthMatchesStdlib(t *testing.T) {
	deep := strings.Repeat("[", 9998) + "0" + strings.Repeat("]", 9998)
	values := []any{
		mToDeep(10000), mToDeep(10001),
		[]mToDeep{10000},
		map[string]any{"a": []mToDeep{9999}},
		// Too deep on its own as well as in place.
		map[string]any{"abc": []any{1, mToDeep(10001)}},
		[]any{"<", mToDeep(10001)},
		stringTaggedField(mToDeep(10000)),
		stringTaggedField(mToDeep(10001)),
	}
	// encoding/json reports the offset in what the method wrote, before its
	// whitespace is dropped and HTML characters escaped.
	for _, prefix := range []string{`{"a":"<","b":`, `{"a":"\u003c","b":`, "{\n \"a\"  :  \"<\", \"b\" : "} {
		value := mToValue(prefix + deep + "}")
		values = append(values, [][][]mToValue{{{value}}}, []any{stringTaggedField(value)})
	}
	for _, v := range values {
		want, wantErr := stdjson.Marshal(v)
		got, gotErr := jsoncolor.Marshal(v)
		requireSameDepthResult(t, want, wantErr, got, gotErr)
	}
}

// mToWhere writes 10000 nested arrays when called at the top level, and
// invalid JSON anywhere else.
type mToWhere struct{}

func (mToWhere) MarshalJSONTo(e *jsontext.Encoder) error {
	if e.StackDepth() > 0 {
		return e.WriteValue(jsontext.Value("!"))
	}
	return mToDeep(10000).MarshalJSONTo(e)
}

// TestMarshal_MarshalJSONToDepthOffsetKept verifies that a method whose
// output is too deep where jsoncolor runs it, but invalid where encoding/json
// runs it, keeps the offset jsoncolor scanned rather than taking the offset of
// encoding/json's different error. jsoncolor runs the method at the top level
// (see #90), so the error itself differs from encoding/json's.
func TestMarshal_MarshalJSONToDepthOffsetKept(t *testing.T) {
	_, wantErr := stdjson.Marshal([]mToWhere{{}})
	require.ErrorContains(t, wantErr, "invalid character '!'")

	_, err := jsoncolor.Marshal([]mToWhere{{}})
	var se *jsoncolor.SyntaxError
	require.ErrorAs(t, err, &se)
	require.Equal(t, "exceeded max depth", se.Error())
	// Past the slice's "[" and the method's 10000 "[".
	require.Equal(t, int64(10001), se.Offset)
}

// TestUnmarshal_UnmarshalJSONFromStringOption verifies that a ",string" field
// whose type has only UnmarshalJSONFrom is decoded with the method, which
// takes precedence over the option, as in encoding/json (#90).
func TestUnmarshal_UnmarshalJSONFromStringOption(t *testing.T) {
	var want, got struct {
		A uFromInt `json:"a,string"`
	}
	require.NoError(t, stdjson.Unmarshal([]byte(`{"a":"3"}`), &want))
	require.NoError(t, jsoncolor.Unmarshal([]byte(`{"a":"3"}`), &got))
	require.Equal(t, want, got)
}

// mtoValue and mtoPtr have json/v2's MarshalJSONTo method, with a value and
// a pointer receiver, which writes a small object.
type (
	mtoValue struct{ A, B int }
	mtoPtr   struct{ A, B int }
)

func (v mtoValue) MarshalJSONTo(enc *jsontext.Encoder) error {
	return mtoWrite(enc, v.A, v.B)
}

func (v *mtoPtr) MarshalJSONTo(enc *jsontext.Encoder) error {
	return mtoWrite(enc, v.A, v.B)
}

func mtoWrite(enc *jsontext.Encoder, a, b int) error {
	for _, t := range []jsontext.Token{
		jsontext.BeginObject, jsontext.String("a"), jsontext.Int(int64(a)),
		jsontext.String("b"), jsontext.Int(int64(b)), jsontext.EndObject,
	} {
		if err := enc.WriteToken(t); err != nil {
			return err
		}
	}
	return nil
}

// BenchmarkEncodeMarshalJSONTo measures encoding fields with json/v2's
// MarshalJSONTo method: a slice of 64 structs of two such fields.
func BenchmarkEncodeMarshalJSONTo(b *testing.B) {
	type rec struct {
		V mtoValue
		P mtoPtr
	}
	v := make([]rec, 64)
	for _, f := range []struct {
		name string
		clrs *jsoncolor.Colors
	}{{"plain", nil}, {"color", jsoncolor.DefaultColors()}} {
		b.Run(f.name, func(b *testing.B) {
			b.ReportAllocs()
			buf := make([]byte, 0, 1<<16)
			for b.Loop() {
				var err error
				if buf, err = jsoncolor.Append(buf[:0], &v, 0, f.clrs, nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// mtoKind is how an mtoCase's MarshalJSONTo method, with a value receiver,
// behaves.
type mtoKind int

const (
	mtoObject   mtoKind = iota // writes {"a":1,"h":"<&>"}
	mtoFail                    // returns an error of its own
	mtoNothing                 // writes nothing
	mtoTwo                     // writes two values
	mtoBadToken                // writes '}' first, which jsontext rejects
	mtoDecline                 // declines with errors.ErrUnsupported
	mtoDeep                    // writes arrays nested 10,001 deep
)

// mtoCase has a MarshalJSONTo method with a value receiver, which behaves as
// K says.
type mtoCase struct {
	K mtoKind
	N int
}

var errMTO = errors.New("mto failed")

func (c mtoCase) MarshalJSONTo(enc *jsontext.Encoder) error {
	switch c.K {
	case mtoObject:
		return mtoWriteAll(enc, jsontext.BeginObject, jsontext.String("a"), jsontext.Int(int64(c.N)),
			jsontext.String("h"), jsontext.String("<&>"), jsontext.EndObject)
	case mtoFail:
		return errMTO
	case mtoNothing:
		return nil
	case mtoTwo:
		return mtoWriteAll(enc, jsontext.Int(1), jsontext.Int(2))
	case mtoBadToken:
		return enc.WriteToken(jsontext.EndObject)
	case mtoDecline:
		return errors.ErrUnsupported
	case mtoDeep:
		for range 10001 {
			if err := enc.WriteToken(jsontext.BeginArray); err != nil {
				return err
			}
		}
		for range 10001 {
			if err := enc.WriteToken(jsontext.EndArray); err != nil {
				return err
			}
		}
	}
	return nil
}

func mtoWriteAll(enc *jsontext.Encoder, toks ...jsontext.Token) error {
	for _, t := range toks {
		if err := enc.WriteToken(t); err != nil {
			return err
		}
	}
	return nil
}

// MtoEmbed embeds mtoCase, whose value-receiver MarshalJSONTo it promotes.
type MtoEmbed struct{ mtoCase }

// TestMarshal_MarshalJSONToValueMatchesStdlib: a value-receiver
// MarshalJSONTo method, which jsoncolor has encoding/json call through a
// pointer to the value (#162), gives the output and the error that
// encoding/json gives the value itself: at the top level, as a field,
// promoted from an embedded field, in a slice and in a map, with HTML
// escaping on and off. A method that writes the wrong amount or a stray
// token inside an object or array fails as it does for the value alone,
// as before (#90).
func TestMarshal_MarshalJSONToValueMatchesStdlib(t *testing.T) {
	for _, k := range []mtoKind{mtoObject, mtoFail, mtoNothing, mtoTwo, mtoBadToken, mtoDecline, mtoDeep} {
		c := mtoCase{K: k, N: 7}
		values := map[string]any{
			"top":      c,
			"field":    struct{ F mtoCase }{c},
			"pointer":  &struct{ F mtoCase }{c},
			"embedded": MtoEmbed{c},
			"slice":    []mtoCase{c, c},
			"map":      map[string]mtoCase{"k": c},
			"nested":   struct{ A []struct{ F mtoCase } }{[]struct{ F mtoCase }{{c}}},
		}
		for name, v := range values {
			for _, html := range []bool{true, false} {
				t.Run(fmt.Sprintf("%d/%s/html=%v", k, name, html), func(t *testing.T) {
					var want, got bytes.Buffer
					se := stdjson.NewEncoder(&want)
					se.SetEscapeHTML(html)
					wantErr := se.Encode(v)
					if name != "top" && name != "embedded" && (k == mtoTwo || k == mtoBadToken) {
						// jsoncolor runs the method as a value of its own,
						// not in the object or array it's in (#90), so a
						// method writing a wrong amount, or a '}', fails as
						// it does for the value alone.
						wantErr = stdjson.NewEncoder(&want).Encode(c)
					}
					je := jsoncolor.NewEncoder(&got)
					je.SetEscapeHTML(html)
					gotErr := je.Encode(v)
					if wantErr != nil {
						require.Error(t, gotErr)
						require.IsType(t, wantErr, gotErr)
						require.Equal(t, wantErr.Error(), gotErr.Error())
						return
					}
					require.NoError(t, gotErr)
					require.Equal(t, want.String(), got.String())
				})
			}
		}
	}
}

// TestAppend_MarshalJSONToAllocs: encoding a field with a MarshalJSONTo
// method allocates nothing of jsoncolor's own (#162): the standard
// library's output goes to a pooled buffer, with options made once, and a
// value-receiver method's value is passed by pointer, not boxed.
func TestAppend_MarshalJSONToAllocs(t *testing.T) {
	if raceEnabled {
		t.Skip("sync.Pool drops some of what is put in it under the race detector")
	}
	tests := []struct {
		name string
		v    any
	}{
		{"value", &struct{ F mtoValue }{}},
		{"pointer", &struct{ F mtoPtr }{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			buf := make([]byte, 0, 4096)
			allocs := testing.AllocsPerRun(100, func() {
				if _, err := jsoncolor.Append(buf[:0], tc.v, 0, nil, nil); err != nil {
					t.Fatal(err)
				}
			})
			require.Equal(t, 0.0, allocs)
		})
	}
}

// mtoDeclJSON's and mtoDeclText's MarshalJSONTo methods, with value
// receivers, decline, and they have a pointer-receiver MarshalJSON and
// MarshalText for encoding/json to go on to where the value is addressable.
type (
	mtoDeclJSON struct{ A int }
	mtoDeclText struct{ A int }
)

func (mtoDeclJSON) MarshalJSONTo(*jsontext.Encoder) error { return errors.ErrUnsupported }
func (*mtoDeclJSON) MarshalJSON() ([]byte, error)         { return []byte(`"ptr"`), nil }
func (mtoDeclText) MarshalJSONTo(*jsontext.Encoder) error { return errors.ErrUnsupported }
func (*mtoDeclText) MarshalText() ([]byte, error)         { return []byte("ptr-text"), nil }

// TestMarshal_MarshalJSONToDeclineAddressable: where a value-receiver
// MarshalJSONTo declines, encoding/json goes on to a pointer-receiver
// method only for an addressable value, such as one reached through a
// pointer or in a slice, and otherwise encodes the value itself. jsoncolor
// does the same (#162): it passes encoding/json a pointer to an addressable
// value, and the value itself otherwise. Previously it always passed the
// value, and so never called the pointer method.
func TestMarshal_MarshalJSONToDeclineAddressable(t *testing.T) {
	j, x := mtoDeclJSON{1}, mtoDeclText{1}
	values := map[string]any{
		"top value":           j,
		"top pointer":         &j,
		"field of value":      struct{ F mtoDeclJSON }{j},
		"field via pointer":   &struct{ F mtoDeclJSON }{j},
		"slice":               []mtoDeclJSON{j},
		"array via pointer":   &[1]mtoDeclJSON{j},
		"array of value":      [1]mtoDeclJSON{j},
		"map value":           map[string]mtoDeclJSON{"k": j},
		"any holding value":   []any{j},
		"any holding pointer": []any{&j},
		"nested via pointer":  &struct{ A []struct{ F mtoDeclJSON } }{[]struct{ F mtoDeclJSON }{{j}}},
		"text top value":      x,
		"text field via ptr":  &struct{ F mtoDeclText }{x},
		"text field of value": struct{ F mtoDeclText }{x},
		"text slice":          []mtoDeclText{x},
		"text map value":      map[string]mtoDeclText{"k": x},
	}
	for name, v := range values {
		t.Run(name, func(t *testing.T) {
			want, wantErr := stdjson.Marshal(v)
			got, gotErr := jsoncolor.Marshal(v)
			require.Equal(t, wantErr, gotErr)
			require.Equal(t, string(want), string(got))
		})
	}
}

// mtoSide's MarshalJSONTo writes, as a string, what an encoder made with
// the options of the one it's given writes for null.
type mtoSide struct{}

func (mtoSide) MarshalJSONTo(enc *jsontext.Encoder) error {
	var side bytes.Buffer
	if err := jsontext.NewEncoder(&side, enc.Options()).WriteToken(jsontext.Null); err != nil {
		return err
	}
	return enc.WriteToken(jsontext.String(side.String()))
}

// TestMarshal_MarshalJSONToOptions: a MarshalJSONTo method gets an encoder
// with the options encoding/json's Encoder gives it, which, unlike
// json/v2's MarshalWrite, don't leave out the newline after a top-level
// value (#162).
func TestMarshal_MarshalJSONToOptions(t *testing.T) {
	for _, v := range []any{mtoSide{}, []mtoSide{{}}, &struct{ F mtoSide }{}} {
		var want bytes.Buffer
		require.NoError(t, stdjson.NewEncoder(&want).Encode(v))
		got, err := jsoncolor.Marshal(v)
		require.NoError(t, err)
		require.Equal(t, strings.TrimSuffix(want.String(), "\n"), string(got))
	}
}

// mtoOffset's MarshalJSONTo writes null, then fails with the encoder's
// OutputOffset.
type mtoOffset struct{}

func (mtoOffset) MarshalJSONTo(enc *jsontext.Encoder) error {
	if err := enc.WriteToken(jsontext.Null); err != nil {
		return err
	}
	return fmt.Errorf("offset=%d", enc.OutputOffset())
}

// TestMarshal_MarshalJSONToEncoderState: the encoder a MarshalJSONTo method
// gets is encoding/json's Encoder's own, so that what it reports, such as
// OutputOffset, is what encoding/json's does (#162).
func TestMarshal_MarshalJSONToEncoderState(t *testing.T) {
	_, want := stdjson.Marshal(mtoOffset{})
	_, got := jsoncolor.Marshal(mtoOffset{})
	require.Error(t, want)
	require.Equal(t, want.Error(), got.Error())
}

type (
	meFrom        struct{}
	meFromWrapped struct{}
	// meFromV2 decodes its value with json/v2, whose error encoding/json
	// converts.
	meFromV2 struct{ V struct{ N int } }
)

func (*meFrom) UnmarshalJSONFrom(*jsontext.Decoder) error { return errMethod }

func (*meFromWrapped) UnmarshalJSONFrom(*jsontext.Decoder) error {
	return fmt.Errorf("meFromWrapped: %w", errMethod)
}

func (m *meFromV2) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	return jsonv2.UnmarshalDecode(dec, &m.V)
}

// TestUnmarshal_MethodErrorMatchesStdlib checks that an error from a
// value's decoding method is returned as encoding/json returns it: the
// same error, unchanged (#125).
func TestUnmarshal_MethodErrorMatchesStdlib(t *testing.T) {
	testCases := append(methodErrorCases(),
		methodErrorCase{name: "from-top", in: `1`, dst: func() any { return &meFrom{} }},
		methodErrorCase{name: "from-field", in: `{"X":1}`, dst: func() any { return &struct{ X meFrom }{} }},
		methodErrorCase{name: "from-pointer-field", in: `{"X":1}`, dst: func() any { return &struct{ X *meFrom }{} }},
		methodErrorCase{name: "from-slice", in: `[1]`, dst: func() any { return &[]meFrom{} }},
		methodErrorCase{name: "from-map-value", in: `{"k":1}`, dst: func() any { return &map[string]meFrom{} }},
		methodErrorCase{
			name: "from-string-field", in: `{"X":"1"}`,
			dst: func() any {
				return &struct {
					X meFrom `json:",string"` //nolint:staticcheck // the option on a type with the method
				}{}
			},
		},
		methodErrorCase{
			name: "from-wrapped-field", in: `{"X":1}`, dst: func() any { return &struct{ X meFromWrapped }{} },
			want: "meFromWrapped: " + errMethod.Error(),
		},
	)
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			wantErr := stdjson.Unmarshal([]byte(tc.in), tc.dst())
			require.Empty(t, errMethod.Field)
			require.Empty(t, errMethod.Struct)
			if tc.want == "" {
				require.True(t, wantErr == error(errMethod), "encoding/json: got %T: %v", wantErr, wantErr) //nolint:errorlint // the same error
			} else {
				require.EqualError(t, wantErr, tc.want)
			}

			gotErr := jsoncolor.Unmarshal([]byte(tc.in), tc.dst())
			require.Empty(t, errMethod.Field)
			require.Empty(t, errMethod.Struct)
			if tc.want == "" {
				require.True(t, gotErr == error(errMethod), "got %T: %v", gotErr, gotErr) //nolint:errorlint // the same error
			} else {
				require.ErrorIs(t, gotErr, errMethod)
				require.EqualError(t, gotErr, tc.want)
			}
		})
	}
}

// TestUnmarshal_UnmarshalJSONFromErrorPath: an *UnmarshalTypeError that an
// UnmarshalJSONFrom method gets from decoding with json/v2, on the decoder
// it's given, has the path and offset in the document, as in encoding/json,
// whose decoder of the document the method reads there too (#139).
func TestUnmarshal_UnmarshalJSONFromErrorPath(t *testing.T) {
	testCases := []struct {
		name string
		in   string
		dst  func() any
	}{
		{name: "top", in: `{"N":"s"}`, dst: func() any { return &meFromV2{} }},
		{name: "field", in: `{"X":{"N":"s"}}`, dst: func() any { return &struct{ X meFromV2 }{} }},
		{name: "nested-field", in: `{"A":{"X":{"N":"s"}}}`, dst: func() any {
			return &struct{ A struct{ X meFromV2 } }{}
		}},
		{name: "pointer-field", in: `{"X":{"N":"s"}}`, dst: func() any { return &struct{ X *meFromV2 }{} }},
		{name: "slice", in: `[{"N":"s"}]`, dst: func() any { return &[]meFromV2{} }},
		{name: "slice-index", in: `[{"N":1}, {"N":2} ,{"N":"s"}]`, dst: func() any { return &[]meFromV2{} }},
		{name: "map", in: `{"k": {"N":"s"}}`, dst: func() any { return &map[string]meFromV2{} }},
		{name: "after-unknown", in: `{"U":[1,{"a":[]}],"X":{"N":"s"}}`, dst: func() any { return &struct{ X meFromV2 }{} }},
		{name: "padded", in: " \n{ \"X\" :\t{ \"N\" : \"s\" } } ", dst: func() any { return &struct{ X meFromV2 }{} }},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var want, got *stdjson.UnmarshalTypeError
			wantErr := stdjson.Unmarshal([]byte(tc.in), tc.dst())
			gotErr := jsoncolor.Unmarshal([]byte(tc.in), tc.dst())
			require.True(t, errors.As(wantErr, &want), "encoding/json: %v", wantErr)
			require.True(t, errors.As(gotErr, &got), "jsoncolor: %v", gotErr)
			require.Equal(t, *want, *got)
			require.Equal(t, wantErr.Error(), gotErr.Error())

			wantErr = stdjson.NewDecoder(strings.NewReader(tc.in)).Decode(tc.dst())
			gotErr = jsoncolor.NewDecoder(strings.NewReader(tc.in)).Decode(tc.dst())
			require.True(t, errors.As(wantErr, &want), "encoding/json Decoder: %v", wantErr)
			require.True(t, errors.As(gotErr, &got), "jsoncolor Decoder: %v", gotErr)
			require.Equal(t, *want, *got, "Decoder")
			require.Equal(t, wantErr.Error(), gotErr.Error(), "Decoder")
		})
	}
}

// msJSON's UnmarshalJSON decodes its value into an int with json/v2, and
// so returns json/v2's error for a value that isn't a number.
type msJSON struct{ N int }

func (m *msJSON) UnmarshalJSON(b []byte) error { return jsonv2.Unmarshal(b, &m.N) }

// msText is as msJSON, for UnmarshalText.
type msText struct{ N int }

func (m *msText) UnmarshalText(b []byte) error { return jsonv2.Unmarshal(b, &m.N) }

// msUnknown's UnmarshalJSON decodes its value into a struct with json/v2,
// rejecting unknown members.
type msUnknown struct{ A int }

func (m *msUnknown) UnmarshalJSON(b []byte) error {
	var v struct{ A int }
	err := jsonv2.Unmarshal(b, &v, jsonv2.RejectUnknownMembers(true))
	m.A = v.A
	return err
}

// msStruct's UnmarshalJSON decodes its value into a struct with json/v2,
// whose error for a member has a JSON pointer, which encoding/json makes
// the path from the value decoded into.
type msStruct struct{ In struct{ V int } }

func (m *msStruct) UnmarshalJSON(b []byte) error { return jsonv2.Unmarshal(b, &m.In) }

// msUnsupported's UnmarshalJSON returns errors.ErrUnsupported in a
// *jsonv2.SemanticError, for which encoding/json returns its own error.
type msUnsupported struct{}

func (*msUnsupported) UnmarshalJSON([]byte) error {
	return &jsonv2.SemanticError{Err: errors.ErrUnsupported}
}

// msSemanticReader is an io.Reader whose error is a *jsonv2.SemanticError.
type msSemanticReader struct{}

func (msSemanticReader) Read([]byte) (int, error) {
	return 0, &jsonv2.SemanticError{GoType: reflect.TypeFor[int](), JSONPointer: "/q", Err: jsonv2.ErrUnknownName}
}

// msReader's UnmarshalJSON returns the error of a jsontext.Decoder whose
// reader fails with a *jsonv2.SemanticError, which encoding/json returns
// as it is: it isn't the method's own.
type msReader struct{}

func (*msReader) UnmarshalJSON([]byte) error {
	_, err := jsontext.NewDecoder(msSemanticReader{}).ReadToken()
	return err
}

// msReadUnmarshal is as msReader, with the error of jsonv2.UnmarshalRead.
type msReadUnmarshal struct{}

func (*msReadUnmarshal) UnmarshalJSON([]byte) error {
	var v int
	return jsonv2.UnmarshalRead(msSemanticReader{}, &v)
}

// msNamed is a named struct type, which encoding/json names in an
// *UnmarshalTypeError's Struct.
type msNamed[T any] struct {
	A int
	X T
}

// msBuilt's UnmarshalJSON returns a *jsonv2.SemanticError it builds.
type msBuilt struct{}

func (*msBuilt) UnmarshalJSON([]byte) error {
	return &jsonv2.SemanticError{JSONKind: '"', GoType: reflect.TypeFor[int](), Err: errMethod}
}

// msWrapped's UnmarshalJSON returns json/v2's error wrapped, which
// encoding/json doesn't convert.
type msWrapped struct{ N int }

func (m *msWrapped) UnmarshalJSON(b []byte) error {
	if err := jsonv2.Unmarshal(b, &m.N); err != nil {
		return fmt.Errorf("msWrapped: %w", err)
	}
	return nil
}

// TestUnmarshal_MethodSemanticErrorMatchesStdlib: a *jsonv2.SemanticError
// that an UnmarshalJSON or UnmarshalText method returns is converted as
// encoding/json converts it, to an *UnmarshalTypeError or the error for an
// unknown field, as it already was from UnmarshalJSONFrom.
func TestUnmarshal_MethodSemanticErrorMatchesStdlib(t *testing.T) {
	type dst struct {
		name string
		in   func(v string) string
		new  func(v any) any
	}
	dsts := []dst{
		{"top", func(v string) string { return v }, func(v any) any { return v }},
		{"field", func(v string) string { return `{"X":` + v + `}` }, func(v any) any {
			return reflect.New(reflect.StructOf([]reflect.StructField{{Name: "X", Type: reflect.TypeOf(v).Elem()}})).Interface()
		}},
		{"slice", func(v string) string { return `[` + v + `,` + v + `]` }, func(v any) any {
			return reflect.New(reflect.SliceOf(reflect.TypeOf(v).Elem())).Interface()
		}},
		{"map", func(v string) string { return `{"k":` + v + `}` }, func(v any) any {
			return reflect.New(reflect.MapOf(reflect.TypeFor[string](), reflect.TypeOf(v).Elem())).Interface()
		}},
	}
	methods := []struct {
		name string
		in   string
		new  func() any
		// named returns a *msNamed of the method's type.
		named func() any
	}{
		{"json", `"x"`, func() any { return new(msJSON) }, func() any { return new(msNamed[msJSON]) }},
		{"text", `"\"x\""`, func() any { return new(msText) }, func() any { return new(msNamed[msText]) }},
		{"struct", `{"V":"x"}`, func() any { return new(msStruct) }, func() any { return new(msNamed[msStruct]) }},
		{"unknown", `{"B":1}`, func() any { return new(msUnknown) }, func() any { return new(msNamed[msUnknown]) }},
		{"built", `1`, func() any { return new(msBuilt) }, func() any { return new(msNamed[msBuilt]) }},
		{"wrapped", `"x"`, func() any { return new(msWrapped) }, func() any { return new(msNamed[msWrapped]) }},
		{"unsupported", `1`, func() any { return new(msUnsupported) }, func() any { return new(msNamed[msUnsupported]) }},
		{"reader", `1`, func() any { return new(msReader) }, func() any { return new(msNamed[msReader]) }},
		{"read-unmarshal", `1`, func() any { return new(msReadUnmarshal) }, func() any { return new(msNamed[msReadUnmarshal]) }},
	}
	for _, m := range methods {
		named := m.named
		dsts := append(dsts, dst{
			"named-field",
			func(v string) string { return `{"A":1,"X":` + v + `}` },
			func(any) any { return named() },
		})
		for _, d := range dsts {
			t.Run(m.name+"/"+d.name, func(t *testing.T) {
				in := d.in(m.in)
				want := stdjson.Unmarshal([]byte(in), d.new(m.new()))
				got := jsoncolor.Unmarshal([]byte(in), d.new(m.new()))
				require.Error(t, want)
				require.IsType(t, want, got, "%v", got)
				require.Equal(t, want.Error(), got.Error())
				requireSameFieldsIfTypeError(t, want, got)

				want = stdjson.NewDecoder(strings.NewReader(in)).Decode(d.new(m.new()))
				got = jsoncolor.NewDecoder(strings.NewReader(in)).Decode(d.new(m.new()))
				require.IsType(t, want, got, "Decoder: %v", got)
				require.Equal(t, want.Error(), got.Error(), "Decoder")
				requireSameFieldsIfTypeError(t, want, got)
			})
		}
	}
}

// requireSameFieldsIfTypeError requires got to have the fields of want if
// want is an *UnmarshalTypeError.
func requireSameFieldsIfTypeError(t *testing.T, want, got error) {
	t.Helper()
	var wantTE, gotTE *stdjson.UnmarshalTypeError
	if errorsAs(want, &wantTE) {
		require.True(t, errorsAs(got, &gotTE))
		require.Equal(t, *wantTE, *gotTE)
	}
}

// msLate's UnmarshalJSON returns its *jsonv2.SemanticError for 1, and for
// 2, having returned it, sets its Err to errors.ErrUnsupported, which
// encoding/json, having checked the error as the method returned it, keeps
// in the *UnmarshalTypeError it converts it to.
type msLate struct{ err jsonv2.SemanticError }

func (m *msLate) UnmarshalJSON(b []byte) error {
	if string(b) == "2" {
		m.err.Err = errors.ErrUnsupported
		return nil
	}
	m.err = jsonv2.SemanticError{JSONKind: '0', GoType: reflect.TypeFor[int]()}
	return &m.err
}

// msUnsupportedReader is an io.Reader whose error is a *jsonv2.SemanticError
// holding errors.ErrUnsupported.
type msUnsupportedReader struct{}

func (msUnsupportedReader) Read([]byte) (int, error) {
	return 0, &jsonv2.SemanticError{Err: errors.ErrUnsupported}
}

// msUnsupportedRead's UnmarshalJSON returns the error of a jsontext.Decoder
// whose reader fails with errors.ErrUnsupported. encoding/json replaces it
// as for any error that wraps errors.ErrUnsupported, and so doesn't stop
// for it, as it would for the reader's error.
type msUnsupportedRead struct{}

func (*msUnsupportedRead) UnmarshalJSON([]byte) error {
	_, err := jsontext.NewDecoder(msUnsupportedReader{}).ReadToken()
	return err
}

// TestUnmarshal_MethodErrorCasesMatchStdlib compares the error and the
// value decoded with encoding/json's for a method's *SemanticError changed
// after it was returned, and for a reader's error holding
// errors.ErrUnsupported, which doesn't stop the decoding, after an earlier
// error that is reported instead.
func TestUnmarshal_MethodErrorCasesMatchStdlib(t *testing.T) {
	type late struct{ X msLate }
	type reader struct {
		A    int
		X    msUnsupportedRead
		Tail int
	}
	tests := []struct {
		name string
		in   string
		new  func() any
	}{
		{"late", `{"X":1,"X":2}`, func() any { return new(late) }},
		{"unsupported-reader", `{"A":"bad","X":1,"Tail":2}`, func() any { return new(reader) }},
		{"unsupported-reader-alone", `{"X":1,"Tail":2}`, func() any { return new(reader) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			wantV, gotV := tc.new(), tc.new()
			want := stdjson.Unmarshal([]byte(tc.in), wantV)
			got := jsoncolor.Unmarshal([]byte(tc.in), gotV)
			require.Error(t, want)
			require.IsType(t, want, got, "%v", got)
			require.Equal(t, want.Error(), got.Error())
			requireSameFieldsIfTypeError(t, want, got)
			require.Equal(t, errors.Is(want, errors.ErrUnsupported), errors.Is(got, errors.ErrUnsupported))
			if _, ok := wantV.(*reader); ok {
				require.Equal(t, wantV, gotV)
			}
		})
	}
}

// msShared's UnmarshalJSON returns the same *jsonv2.SemanticError each
// time, one that encoding/json's conversion changes in place.
type msShared struct{}

var msSharedErr = &jsonv2.SemanticError{
	JSONKind: '"', JSONValue: jsontext.Value(`"1x"`), GoType: reflect.TypeFor[int](), Err: strconv.ErrSyntax,
}

func (*msShared) UnmarshalJSON([]byte) error { return msSharedErr }

// msSharedSyntax is as msShared, with a *SemanticError whose Err is a
// *jsontext.SyntacticError, which encoding/json's conversion changes too.
type msSharedSyntax struct{}

var msSharedSyntaxErr = &jsonv2.SemanticError{
	JSONKind: '0', GoType: reflect.TypeFor[int](), Err: &jsontext.SyntacticError{Err: io.ErrUnexpectedEOF},
}

func (*msSharedSyntax) UnmarshalJSON([]byte) error { return msSharedSyntaxErr }

// TestUnmarshal_MethodSemanticErrorShared: converting a *SemanticError a
// method returns doesn't change it, as encoding/json's conversion does, so
// that a method may return the same error again, or to other goroutines
// (#125). Each conversion gives the error encoding/json gives the first
// time, and concurrent decodes don't race.
func TestUnmarshal_MethodSemanticErrorShared(t *testing.T) {
	syntaxErr, _ := msSharedSyntaxErr.Err.(*jsontext.SyntacticError)
	tests := []struct {
		name string
		new  func() any
		// snapshot returns a copy of what the conversion may change.
		snapshot func() any
		restore  func(any)
	}{
		{"semantic", func() any { return new(msShared) },
			func() any { return *msSharedErr },
			func(v any) { *msSharedErr, _ = v.(jsonv2.SemanticError) }},
		{"nested-syntactic", func() any { return new(msSharedSyntax) },
			func() any { return [2]any{*msSharedSyntaxErr, *syntaxErr} },
			func(v any) {
				a, _ := v.([2]any)
				*msSharedSyntaxErr, _ = a[0].(jsonv2.SemanticError)
				*syntaxErr, _ = a[1].(jsontext.SyntacticError)
			}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			orig := tc.snapshot()
			var want error
			func() {
				defer tc.restore(orig)
				want = stdjson.Unmarshal([]byte(`0`), tc.new())
			}()
			require.IsType(t, &stdjson.UnmarshalTypeError{}, want)

			for range 2 {
				got := jsoncolor.Unmarshal([]byte(`0`), tc.new())
				require.Equal(t, want.Error(), got.Error())
				requireSameFieldsIfTypeError(t, want, got)
				require.Equal(t, orig, tc.snapshot(), "the method's error changed")
			}

			var wg sync.WaitGroup
			for range 8 {
				wg.Go(func() {
					got := jsoncolor.Unmarshal([]byte(`0`), tc.new())
					assert.Equal(t, want.Error(), got.Error())
				})
			}
			wg.Wait()
			require.Equal(t, orig, tc.snapshot(), "the method's error changed")
		})
	}
}

// Types with UnmarshalJSONFrom for TestUnmarshal_UnmarshalJSONFromMatchesStdlib.
type (
	// ufValue stores the value it reads, prefixed by "F:".
	ufValue struct{ S string }
	// ufErr fails without reading.
	ufErr struct{ S string }
	// ufUnsupported declines, without reading, so its UnmarshalJSON is used.
	ufUnsupported struct{ S string }
	// ufUnsupportedPlain declines, without reading, so it decodes as a
	// struct.
	ufUnsupportedPlain struct{ A int }
	// ufAll has every unmarshaling method: UnmarshalJSONFrom is used.
	ufAll struct{ S string }
	// ufAny decodes the value into an any, through json/v2, with the
	// options it is called with.
	ufAny struct{ V any }
	// ufNone reads nothing, which json/v2 reports.
	ufNone struct{ S string }
	// ufInt is an integer type with UnmarshalJSONFrom.
	ufInt int
	// ufByte is a byte type with UnmarshalJSONFrom.
	ufByte byte
	// ufDeclineInt declines, without reading, so it decodes as an int.
	ufDeclineInt int
	// ufOpts records options it is called with, and reads the value.
	ufOpts struct{ Stringify, RejectUnknown bool }
	// ufMutate reads a token, and then declines, which json/v2 reports.
	ufMutate struct{ S string }
	// ufPartial reads only the first token of the value.
	ufPartial struct{ S string }
	// ufEOF returns io.EOF, without reading.
	ufEOF struct{ S string }
	// ufStrictV2 decodes the value with json/v2's own error reporting and
	// rejecting unknown members.
	ufStrictV2 struct{ A int }
	// ufNilDest decodes the value into nil, with json/v2's own error
	// reporting.
	ufNilDest struct{ S string }
	// ufOuter has ufValue's method, promoted from its embedded field.
	ufOuter struct {
		ufValue
		B int
	}
)

func (u *ufValue) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	v, err := dec.ReadValue()
	if err != nil {
		return err
	}
	u.S = "F:" + string(v)
	return nil
}

func (u *ufErr) UnmarshalJSONFrom(*jsontext.Decoder) error { return errors.New("ufErr: refused") }

func (u *ufUnsupported) UnmarshalJSONFrom(*jsontext.Decoder) error { return errors.ErrUnsupported }

func (u *ufUnsupported) UnmarshalJSON(b []byte) error {
	u.S = "J:" + string(b)
	return nil
}

func (u *ufUnsupportedPlain) UnmarshalJSONFrom(*jsontext.Decoder) error {
	return errors.ErrUnsupported
}

func (u *ufAll) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	v, err := dec.ReadValue()
	if err != nil {
		return err
	}
	u.S = "F:" + string(v)
	return nil
}

func (u *ufAll) UnmarshalJSON(b []byte) error {
	u.S = "J:" + string(b)
	return nil
}

func (u *ufAll) UnmarshalText(b []byte) error {
	u.S = "T:" + string(b)
	return nil
}

func (u *ufAny) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	return jsonv2.UnmarshalDecode(dec, &u.V)
}

func (u *ufNone) UnmarshalJSONFrom(*jsontext.Decoder) error { return nil }

func (u *ufDeclineInt) UnmarshalJSONFrom(*jsontext.Decoder) error { return errors.ErrUnsupported }

func (u *ufOpts) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	u.Stringify, _ = jsonv2.GetOption(dec.Options(), jsonv2.StringifyNumbers)
	u.RejectUnknown, _ = jsonv2.GetOption(dec.Options(), jsonv2.RejectUnknownMembers)
	return dec.SkipValue()
}

func (u *ufMutate) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if _, err := dec.ReadToken(); err != nil {
		return err
	}
	return errors.ErrUnsupported
}

func (u *ufEOF) UnmarshalJSONFrom(*jsontext.Decoder) error { return io.EOF }

func (u *ufStrictV2) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var v struct{ A int }
	err := jsonv2.UnmarshalDecode(dec, &v, jsonv2.RejectUnknownMembers(true), stdjson.ReportErrorsWithLegacySemantics(false))
	u.A = v.A
	return err
}

func (u *ufNilDest) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	return jsonv2.UnmarshalDecode(dec, nil, stdjson.ReportErrorsWithLegacySemantics(false))
}

func (u *ufPartial) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	tok, err := dec.ReadToken()
	u.S = tok.String()
	return err
}

func (u *ufInt) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	v, err := dec.ReadValue()
	if err != nil {
		return err
	}
	*u = ufInt(len(v))
	return nil
}

func (u *ufByte) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	v, err := dec.ReadValue()
	if err != nil {
		return err
	}
	*u = ufByte('a' + len(v))
	return nil
}

// unmarshalFromInputs are the JSON values decoded into each destination.
var unmarshalFromInputs = []string{
	`"x"`, `"YWJj"`, `1`, `-2.5`, `true`, `null`, `{}`, `{"A":1,"S":"s"}`, `[]`, `[1,"a"]`,
	` "padded" `, `{"A":{"B":[1,2,{"C":null}]}}`, `12345678901234567890`,
}

// TestUnmarshal_UnmarshalJSONFromMatchesStdlib decodes each of
// unmarshalFromInputs, alone and as a field, element or map value, into
// types with UnmarshalJSONFrom, and requires what encoding/json gives: the
// same value and the same error, by type and message.
func TestUnmarshal_UnmarshalJSONFromMatchesStdlib(t *testing.T) {
	ip := func(v ufValue) *ufValue { return &v }
	dests := []struct {
		name string
		mk   func() any
		wrap func(in string) string // the document holding the input
	}{
		{"value", func() any { return &ufValue{S: "orig"} }, nil},
		{"pointer", func() any { var p *ufValue; return &p }, nil},
		{"pointer-set", func() any { return func() any { p := ip(ufValue{S: "orig"}); return &p }() }, nil},
		{"err", func() any { return &ufErr{} }, nil},
		{"unsupported", func() any { return &ufUnsupported{} }, nil},
		{"unsupported-plain", func() any { return &ufUnsupportedPlain{A: 7} }, nil},
		{"all", func() any { return &ufAll{} }, nil},
		{"any", func() any { return &ufAny{} }, nil},
		{"none", func() any { return &ufNone{} }, nil},
		{"int", func() any { var n ufInt; return &n }, nil},
		{"outer", func() any { return &ufOuter{B: 3} }, nil},
		{"field", func() any {
			return &struct {
				A int
				X ufValue
			}{}
		}, func(in string) string { return `{"A":1,"X":` + in + `}` }},
		{"field-pointer", func() any {
			return &struct{ X *ufValue }{}
		}, func(in string) string { return `{"X":` + in + `}` }},
		{"field-err", func() any {
			return &struct{ X ufErr }{}
		}, func(in string) string { return `{"X":` + in + `}` }},
		{"field-unsupported-plain", func() any {
			return &struct{ X ufUnsupportedPlain }{}
		}, func(in string) string { return `{"X":` + in + `}` }},
		{"field-string-option", func() any {
			return &struct {
				X ufInt `json:",string"`
			}{}
		}, func(in string) string { return `{"X":` + in + `}` }},
		{"slice", func() any { return &[]ufValue{} }, func(in string) string { return `[` + in + `,` + in + `]` }},
		{"array", func() any { return &[2]ufValue{} }, func(in string) string { return `[` + in + `]` }},
		{"map-value", func() any { return &map[string]ufValue{} }, func(in string) string { return `{"k":` + in + `}` }},
		{"map-key", func() any { return &map[ufInt]int{} }, func(in string) string {
			if strings.HasPrefix(strings.TrimSpace(in), `"`) {
				return `{` + in + `:1}`
			}
			return `{"` + strings.TrimSpace(in) + `":1}`
		}},
		{"opts", func() any { return &ufOpts{} }, nil},
		{"field-opts", func() any {
			return &struct{ X ufOpts }{}
		}, func(in string) string { return `{"X":` + in + `}` }},
		{"field-opts-string-option", func() any {
			return &struct {
				X ufOpts `json:",string"`
			}{}
		}, func(in string) string { return `{"X":` + in + `}` }},
		{"field-decline-string-option", func() any {
			return &struct {
				X ufDeclineInt `json:",string"`
			}{X: 7}
		}, func(in string) string { return `{"X":` + in + `}` }},
		{"field-decline-string-option-pointer", func() any {
			n := ufDeclineInt(7)
			return &struct {
				X *ufDeclineInt `json:",string"`
			}{X: &n}
		}, func(in string) string { return `{"X":` + in + `}` }},
		{"mutate", func() any { return &ufMutate{} }, nil},
		{"eof", func() any { return &ufEOF{} }, nil},
		{"field-eof", func() any {
			return &struct{ X ufEOF }{}
		}, func(in string) string { return `{"X":` + in + `}` }},
		{"strict-v2", func() any { return &ufStrictV2{} }, nil},
		{"nil-dest", func() any { return &ufNilDest{} }, nil},
		{"partial", func() any { return &ufPartial{} }, nil},
		{"embeds-number", func() any { return &struct{ stdjson.Number }{} }, nil},
		{"field-number-string-option", func() any {
			return &struct {
				N stdjson.Number `json:",string"`
			}{}
		}, func(in string) string { return `{"N":` + in + `}` }},
		{"any-holding-pointer", func() any { var x any = &ufValue{}; return &x }, nil},
		{"bytes-of-method-byte", func() any { return &[]ufByte{} }, nil},
	}
	// The inputs used, where not all are. Into a slice or a struct, a value
	// of another kind gives an *UnmarshalTypeError whose Value differs from
	// encoding/json's, for every slice and struct type (#90); a struct
	// whose method declines is decoded as a struct. As a map key, an input
	// with a string inside isn't valid JSON.
	objectOrNull := func(in string) bool { return in == `{}` || in == `{"A":1,"S":"s"}` || in == `null` }
	only := map[string]func(in string) bool{
		"bytes-of-method-byte":    func(in string) bool { return strings.IndexAny(in[:1], `["n`) == 0 },
		"unsupported-plain":       objectOrNull,
		"field-unsupported-plain": objectOrNull,
		"map-key":                 func(in string) bool { return !strings.Contains(strings.Trim(in, ` "`), `"`) },
	}
	for _, dst := range dests {
		for _, in := range unmarshalFromInputs {
			if f := only[dst.name]; f != nil && !f(in) {
				continue
			}
			doc := in
			if dst.wrap != nil {
				doc = dst.wrap(in)
			}
			t.Run(dst.name+"/"+in, func(t *testing.T) {
				want, got := dst.mk(), dst.mk()
				wantErr := stdjson.Unmarshal([]byte(doc), want)
				gotErr := jsoncolor.Unmarshal([]byte(doc), got)
				require.Equal(t, showDeep(reflect.ValueOf(want).Elem()), showDeep(reflect.ValueOf(got).Elem()), "value; doc %s", doc)
				requireSameUnmarshalFromError(t, wantErr, gotErr)
			})
		}
	}
}

// TestDecoder_UnmarshalJSONFromOptions checks that a Decoder's UseNumber
// and DisallowUnknownFields reach what UnmarshalJSONFrom decodes, as in
// encoding/json.
func TestDecoder_UnmarshalJSONFromOptions(t *testing.T) {
	const doc = `{"V":{"N":1.5,"M":{"X":1}}}`
	for _, useNumber := range []bool{false, true} {
		std := stdjson.NewDecoder(bytes.NewReader([]byte(doc)))
		jc := jsoncolor.NewDecoder(bytes.NewReader([]byte(doc)))
		if useNumber {
			std.UseNumber()
			jc.UseNumber()
		}
		var want, got struct{ V ufAny }
		require.NoError(t, std.Decode(&want))
		require.NoError(t, jc.Decode(&got))
		require.Equal(t, fmt.Sprintf("%#v", want), fmt.Sprintf("%#v", got), "UseNumber %v", useNumber)
	}

	type inner struct{ A int }
	type wrapped struct{ X ufStrict }
	_ = inner{}
	for _, in := range []string{`{"X":{"A":1}}`, `{"X":{"A":1,"B":2}}`} {
		std := stdjson.NewDecoder(bytes.NewReader([]byte(in)))
		jc := jsoncolor.NewDecoder(bytes.NewReader([]byte(in)))
		std.DisallowUnknownFields()
		jc.DisallowUnknownFields()
		var want, got wrapped
		wantErr := std.Decode(&want)
		gotErr := jc.Decode(&got)
		require.Equal(t, want, got, in)
		require.Equal(t, fmt.Sprint(wantErr), fmt.Sprint(gotErr), in)
	}
}

// ufStrict decodes the value into a struct through json/v2, with the
// options it is called with.
type ufStrict struct{ A int }

func (u *ufStrict) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var v struct{ A int }
	if err := jsonv2.UnmarshalDecode(dec, &v); err != nil {
		return err
	}
	u.A = v.A
	return nil
}

// showDeep formats v, following pointers and interfaces, so that values
// that hold equal pointers compare equal.
func showDeep(v reflect.Value) string {
	switch v.Kind() { //nolint:exhaustive // the rest are formatted as they are
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return "nil"
		}
		if v.Kind() == reflect.Interface {
			return "(" + v.Elem().Type().String() + ")" + showDeep(v.Elem())
		}
		return "&" + showDeep(v.Elem())
	case reflect.Struct:
		parts := make([]string, v.NumField())
		for i := range parts {
			parts[i] = v.Type().Field(i).Name + ":" + showDeep(v.Field(i))
		}
		return v.Type().String() + "{" + strings.Join(parts, " ") + "}"
	case reflect.Slice, reflect.Array:
		if v.Kind() == reflect.Slice && v.IsNil() {
			return "nil"
		}
		parts := make([]string, v.Len())
		for i := range parts {
			parts[i] = showDeep(v.Index(i))
		}
		return "[" + strings.Join(parts, " ") + "]"
	case reflect.Map:
		if v.IsNil() {
			return "nil"
		}
		var parts []string
		for it := v.MapRange(); it.Next(); {
			parts = append(parts, showDeep(it.Key())+":"+showDeep(it.Value()))
		}
		slices.Sort(parts)
		return "map[" + strings.Join(parts, " ") + "]"
	}
	return fmt.Sprintf("%#v", v)
}

// requireSameUnmarshalFromError requires got to be the error want is: of
// the same type, and for an *UnmarshalTypeError with the same Value, Type
// and Err, or otherwise with the same message. As in
// TestUnmarshal_MapKeyMatchesStdlib, an *UnmarshalTypeError's Field and
// Struct, which jsoncolor names differently, aren't compared.
func requireSameUnmarshalFromError(t *testing.T, want, got error) {
	t.Helper()
	if want == nil {
		require.NoError(t, got)
		return
	}
	require.Error(t, got, "encoding/json: %v", want)
	require.IsType(t, want, got, "encoding/json: %v; jsoncolor: %v", want, got)
	var wantTE, gotTE *stdjson.UnmarshalTypeError
	if !errors.As(want, &wantTE) {
		require.Equal(t, want.Error(), got.Error())
		return
	}
	require.ErrorAs(t, got, &gotTE)
	require.Equal(t, wantTE.Value, gotTE.Value, "Value")
	require.Equal(t, wantTE.Type, gotTE.Type, "Type")
	require.Equal(t, fmt.Sprint(wantTE.Err), fmt.Sprint(gotTE.Err), "Err")
}

// ufPlain and ufDecline are the same struct, but ufDecline's
// UnmarshalJSONFrom declines.
type (
	ufPlain struct {
		A string
		B jsoncolor.RawMessage
		N jsoncolor.Number
	}
	ufDecline ufPlain
)

func (u *ufDecline) UnmarshalJSONFrom(*jsontext.Decoder) error { return errors.ErrUnsupported }

// TestParse_UnmarshalJSONFromDeclines checks that a value whose
// UnmarshalJSONFrom declines is decoded as it would be without the method,
// with Parse's flags, which encoding/json doesn't have: the same value,
// sharing the input's memory where it would, the same error, and the same
// rest of the input.
func TestParse_UnmarshalJSONFromDeclines(t *testing.T) {
	docs := []string{
		`{"a":"x","b":[1],"n":2} `, `{"A":"x","B":[1],"N":2}`, `{"A":"x\ty"}`,
		`null`, `1`, `[]`, `{"A":1}`,
	}
	flags := []jsoncolor.ParseFlags{
		0, jsoncolor.DontMatchCaseInsensitiveStructFields, jsoncolor.ZeroCopy,
		jsoncolor.ZeroCopy | jsoncolor.DontMatchCaseInsensitiveStructFields, jsoncolor.DisallowUnknownFields,
	}
	for _, doc := range docs {
		for _, f := range flags {
			in := []byte(doc)
			var plain ufPlain
			var decl ufDecline
			plainRest, plainErr := jsoncolor.Parse(in, &plain, f)
			declRest, declErr := jsoncolor.Parse(in, &decl, f)
			require.Equal(t, plain, ufPlain(decl), "%s %v", doc, f)
			require.Equal(t, fmt.Sprint(plainErr), strings.ReplaceAll(fmt.Sprint(declErr), "ufDecline", "ufPlain"), "%s %v", doc, f)
			require.Equal(t, string(plainRest), string(declRest), "%s %v", doc, f)
			require.Equal(t, sharesMemory(in, []byte(plain.A)), sharesMemory(in, []byte(decl.A)), "A: %s %v", doc, f)
			require.Equal(t, sharesMemory(in, plain.B), sharesMemory(in, decl.B), "B: %s %v", doc, f)
			require.Equal(t, sharesMemory(in, []byte(plain.N)), sharesMemory(in, []byte(decl.N)), "N: %s %v", doc, f)
		}
	}
}

// sharesMemory reports whether b, if not empty, is within in.
func sharesMemory(in, b []byte) bool {
	if len(b) == 0 {
		return false
	}
	start := uintptr(unsafe.Pointer(unsafe.SliceData(in)))
	p := uintptr(unsafe.Pointer(unsafe.SliceData(b)))
	return p >= start && p < start+uintptr(len(in))
}

// TestDecoder_UnmarshalJSONFromEOF checks that io.EOF from UnmarshalJSONFrom
// is an error about the value, not the end of the stream, as in
// encoding/json: the next value is still decoded, and only then does the
// stream end.
func TestDecoder_UnmarshalJSONFromEOF(t *testing.T) {
	const in = `{} 42`
	std := stdjson.NewDecoder(strings.NewReader(in))
	jc := jsoncolor.NewDecoder(strings.NewReader(in))

	var wantV, gotV ufEOF
	wantErr, gotErr := std.Decode(&wantV), jc.Decode(&gotV)
	require.IsType(t, wantErr, gotErr)
	require.Equal(t, wantErr.Error(), gotErr.Error())
	require.NotErrorIs(t, gotErr, io.EOF)

	var wantN, gotN int
	require.NoError(t, std.Decode(&wantN))
	require.NoError(t, jc.Decode(&gotN))
	require.Equal(t, wantN, gotN)

	require.ErrorIs(t, std.Decode(&wantN), io.EOF)
	require.ErrorIs(t, jc.Decode(&gotN), io.EOF)
}

// TestUnmarshal_UnmarshalJSONFromEOFTrailing checks that input after the
// value is reported in preference to io.EOF from UnmarshalJSONFrom, as in
// encoding/json, with the error jsoncolor gives for input after any value.
func TestUnmarshal_UnmarshalJSONFromEOFTrailing(t *testing.T) {
	for _, doc := range []string{`{} xyz`, `{"X":{}} xyz`} {
		var plain map[string]any
		want := jsoncolor.Unmarshal([]byte(doc), &plain)
		require.ErrorContains(t, want, "invalid character 'x' after top-level value", doc)

		var top ufEOF
		var field struct{ X ufEOF }
		for _, dst := range []any{&top, &field} {
			got := jsoncolor.Unmarshal([]byte(doc), dst)
			require.IsType(t, want, got, doc)
			require.Equal(t, want.Error(), got.Error(), doc)
		}
	}
}

// ufCompact compacts the value it reads, which jsontext.Value.Compact
// does in place.
type ufCompact struct{}

func (*ufCompact) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	v, err := dec.ReadValue()
	if err != nil {
		return err
	}
	return v.Compact()
}

var errUFRejected = errors.New("rejected")

// ufEditText overwrites the bytes it is given, then fails.
type ufEditText struct{}

func (*ufEditText) UnmarshalText(b []byte) error {
	b[0] = '\n'
	return errUFRejected
}

// ufNestedText decodes its value with ufEditText's UnmarshalText.
type ufNestedText struct{}

func (*ufNestedText) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	return jsonv2.UnmarshalDecode(dec, new(ufEditText))
}

// TestUnmarshal_UnmarshalJSONFromEditsValue: a method that changes the
// memory of the value it reads, as jsontext.Value.Compact does, or a
// method it calls, gets the error encoding/json gives, and leaves
// jsoncolor's input as it was. jsoncolor checks the input's syntax after
// an error, so a method changing the input made that check fail.
func TestUnmarshal_UnmarshalJSONFromEditsValue(t *testing.T) {
	type compactField struct {
		A ufCompact
		B int
	}
	tests := []struct {
		name string
		doc  string
		new  func() any
	}{
		{"field", `{"A": { "a" : 1 }, "B": "x"}`, func() any { return new(compactField) }},
		{"element", `[{"A": { "a" : 1 }, "B": "x"}]`, func() any { return new([]compactField) }},
		// Over the 64 bytes held in the method's decoder.
		{"field-long", `{"A": { "a" : 1, "b" : "` + strings.Repeat("y", 80) + `" }, "B": "x"}`, func() any { return new(compactField) }},
		{"nested-text", `"x"`, func() any { return new(ufNestedText) }},
		{"nested-text-field", `{"X": "x", "Y": 1}`, func() any { return new(struct{ X ufNestedText }) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			want := stdjson.Unmarshal([]byte(tc.doc), tc.new())
			require.Error(t, want)

			in := []byte(tc.doc)
			got := jsoncolor.Unmarshal(in, tc.new())
			require.IsType(t, want, got)
			require.Equal(t, want.Error(), got.Error())
			require.Equal(t, tc.doc, string(in), "input changed")

			got = jsoncolor.NewDecoder(strings.NewReader(tc.doc)).Decode(tc.new())
			require.IsType(t, want, got)
			require.Equal(t, want.Error(), got.Error())
		})
	}
}

// ufDeclineEditText declines in UnmarshalJSONFrom, so that ufEditText's
// UnmarshalText decodes it.
type ufDeclineEditText struct{ ufEditText }

func (*ufDeclineEditText) UnmarshalJSONFrom(*jsontext.Decoder) error {
	return errors.ErrUnsupported
}

// TestUnmarshal_UnmarshalJSONFromDeclinedEdits: when an UnmarshalJSONFrom
// method declines, the UnmarshalText decoding falls back to gets a copy of
// its bytes, which the document decoder reads (#139), so changing them
// doesn't change the input, and jsoncolor returns the method's error, as
// encoding/json does, rather than a *SyntaxError about the changed bytes
// (#152).
func TestUnmarshal_UnmarshalJSONFromDeclinedEdits(t *testing.T) {
	const doc = `"x"`
	want := stdjson.Unmarshal([]byte(doc), new(ufDeclineEditText))
	require.ErrorIs(t, want, errUFRejected)

	in := []byte(doc)
	got := jsoncolor.Unmarshal(in, new(ufDeclineEditText))
	require.True(t, got == error(errUFRejected), "got %T: %v", got, got) //nolint:errorlint // the same error
	require.Equal(t, doc, string(in), "input changed")
}

// udPos records the position of the decoder its UnmarshalJSONFrom method
// reads, then reads its value.
type udPos struct {
	Offset  int64
	Pointer jsontext.Pointer
	Depth   int
}

func (u *udPos) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	u.Offset, u.Pointer, u.Depth = dec.InputOffset(), dec.StackPointer(), dec.StackDepth()
	return dec.SkipValue()
}

// udDecline declines to decode its value, so that its fields, which hold
// udPos values, are decoded as they would be without the method.
type udDecline struct {
	A udPos
	B []udPos
}

func (*udDecline) UnmarshalJSONFrom(*jsontext.Decoder) error { return errors.ErrUnsupported }

// TestUnmarshal_UnmarshalJSONFromPosition: an UnmarshalJSONFrom method reads
// the document's own decoder, at its value, as in encoding/json, so its
// InputOffset, StackPointer and StackDepth are those in the document
// (#139), through Unmarshal and a Decoder, for every method in it.
func TestUnmarshal_UnmarshalJSONFromPosition(t *testing.T) {
	type pos2 struct {
		A udPos
		N int
		B *udPos
	}
	type taggedPos struct {
		F udPos `json:",string"`
	}
	tests := []struct {
		name string
		in   string
		new  func() any
	}{
		{"top", ` {"a":1} `, func() any { return new(udPos) }},
		{"fields", `{"A":1,"N":2,"B":[3]}`, func() any { return new(pos2) }},
		{"padded", " {\n \"A\" :\t1 , \"N\":2, \"B\" : { } } ", func() any { return new(pos2) }},
		{"unknown-between", `{"U":{"x":[1,2,{"y":null}]},"A":"a","V":[],"B":true}`, func() any { return new(pos2) }},
		{"duplicate", `{"A":1,"A":2,"B":3,"B":4}`, func() any { return new(pos2) }},
		{"slice", `[1, [2,3], {"x":4}, "s", null, true]`, func() any { return new([]udPos) }},
		{"nested-slices", `[[1,2],[],[3,[4]]]`, func() any { return new([][]udPos) }},
		{"array", `[1,2,3]`, func() any { return new([2]udPos) }},
		{"map", `{"a":1,"b":[2],"c":{"d":3}}`, func() any { return new(map[string]udPos) }},
		{"nested", `{"X":[{"A":1,"B":2},{"A":3}]}`, func() any {
			return new(struct{ X []pos2 })
		}},
		{"interface-after-legacy-edit", `{"A":"x","B":{"F":2}}`, func() any {
			return &struct{ A, B any }{A: &editJSON{edit: true}, B: new(taggedPos)}
		}},
		{"legacy-edit-between-interfaces", `{"A":{"F":1},"B":"x","C":` + strings.Repeat(" ", 8192) + `{"F":2}}`, func() any {
			return &struct{ A, B, C any }{A: new(taggedPos), B: &editJSON{edit: true}, C: new(taggedPos)}
		}},
		{"declined", `{"A":1,"B":[2,{"c":3}]}`, func() any { return new(udDecline) }},
		{"declined-in-slice", `[{"A":1,"B":[2]},{"B":[3,4],"A":5}]`, func() any { return new([]udDecline) }},
		{"escaped-names", `{"\u0041":1,"N":2,"\u0042":3}`, func() any { return new(pos2) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			want, got := tc.new(), tc.new()
			require.NoError(t, stdjson.Unmarshal([]byte(tc.in), want))
			require.NoError(t, jsoncolor.Unmarshal([]byte(tc.in), got))
			require.Equal(t, want, got)

			want, got = tc.new(), tc.new()
			require.NoError(t, stdjson.NewDecoder(strings.NewReader(tc.in)).Decode(want))
			require.NoError(t, jsoncolor.NewDecoder(strings.NewReader(tc.in)).Decode(got))
			require.Equal(t, want, got, "Decoder")
		})
	}
}

// udBuilt's UnmarshalJSONFrom reads its value and returns a
// *jsonv2.SemanticError it builds, with no JSON pointer or offset.
type udBuilt struct{}

func (*udBuilt) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := dec.SkipValue(); err != nil {
		return err
	}
	return &jsonv2.SemanticError{JSONKind: '"', GoType: reflect.TypeFor[int](), Err: errors.New("bad")}
}

// udOwn's UnmarshalJSONFrom reads its value, then decodes it with json/v2
// into an int, with a decoder of its own.
type udOwn int

func (u *udOwn) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	v, err := dec.ReadValue()
	if err != nil {
		return err
	}
	var n int
	err = jsonv2.Unmarshal(v, &n)
	*u = udOwn(n)
	return err
}

// TestUnmarshal_UnmarshalJSONFromOwnErrorMatchesStdlib: a *SemanticError
// that an UnmarshalJSONFrom method builds, or gets from a decoder of its
// own, has no path or offset in the document, and encoding/json adds none
// as it converts it; jsoncolor neither (#158). Previously jsoncolor added
// the path, offset and type of the value.
func TestUnmarshal_UnmarshalJSONFromOwnErrorMatchesStdlib(t *testing.T) {
	type built struct{ F udBuilt }
	type own struct{ X udOwn }
	tests := []struct {
		name string
		in   string
		new  func() any
	}{
		{"built-top", `"x"`, func() any { return new(udBuilt) }},
		{"built-field", `{"F":"x"}`, func() any { return new(built) }},
		{"built-slice", `[1,"x"]`, func() any { return new([]udBuilt) }},
		{"built-map", `{"k":"x"}`, func() any { return new(map[string]udBuilt) }},
		{"own-top", `"bad"`, func() any { return new(udOwn) }},
		{"own-field", `{"X":"bad"}`, func() any { return new(own) }},
		{"own-slice", `[1,"bad"]`, func() any { return new([]udOwn) }},
		{"own-nested", `{"A":[{"X":"bad"}]}`, func() any { return new(struct{ A []own }) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for _, dec := range []bool{false, true} {
				var want, got error
				if dec {
					want = stdjson.NewDecoder(strings.NewReader(tc.in)).Decode(tc.new())
					got = jsoncolor.NewDecoder(strings.NewReader(tc.in)).Decode(tc.new())
				} else {
					want = stdjson.Unmarshal([]byte(tc.in), tc.new())
					got = jsoncolor.Unmarshal([]byte(tc.in), tc.new())
				}
				require.Error(t, want)
				require.IsType(t, want, got, "Decoder %v: %v", dec, got)
				require.Equal(t, want.Error(), got.Error(), "Decoder %v", dec)
				var wantTE, gotTE *stdjson.UnmarshalTypeError
				if errors.As(want, &wantTE) {
					require.True(t, errors.As(got, &gotTE))
					require.Equal(t, *wantTE, *gotTE, "Decoder %v", dec)
				}
			}
		})
	}
}

// udOverread's UnmarshalJSONFrom reads its value and the next member of the
// object it's in, which encoding/json reports as not reading exactly one
// value, and doesn't decode again.
type udOverread struct{}

func (*udOverread) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	for range 3 { // its value, the next name, and that member's value
		if _, err := dec.ReadToken(); err != nil {
			return err
		}
	}
	return nil
}

// TestUnmarshal_UnmarshalJSONFromAfterOverread: after a method reads past
// its value, the methods of the values past where it read still read the
// document decoder, as in encoding/json, so their position is that in the
// document. jsoncolor decodes a value the method read past, which
// encoding/json skips, with a decoder of the value alone; decoding fails
// with the same error either way.
func TestUnmarshal_UnmarshalJSONFromAfterOverread(t *testing.T) {
	type doc struct {
		A    udOverread
		B, C udPos
	}
	const in = `{"A":1,"B":2,"C":3}`
	var want, got doc
	wantErr := stdjson.Unmarshal([]byte(in), &want)
	gotErr := jsoncolor.Unmarshal([]byte(in), &got)
	require.Error(t, wantErr)
	require.Equal(t, wantErr.Error(), gotErr.Error())
	require.Equal(t, want.C, got.C)
	require.Equal(t, udPos{}, want.B, "encoding/json decoded B")
	require.Equal(t, udPos{Offset: 0, Pointer: "", Depth: 0}, got.B, "B's own decoder")
}

// udTwo's UnmarshalJSONFrom reads two values.
type udTwo struct{}

func (*udTwo) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := dec.SkipValue(); err != nil {
		return err
	}
	return dec.SkipValue()
}

// TestParse_UnmarshalJSONFromRest: through Parse, an UnmarshalJSONFrom
// method's decoder reads only the value Parse decodes, not the input after
// it, which Parse returns as the rest. A method that reads past the value
// fails as in encoding/json for that value alone.
func TestParse_UnmarshalJSONFromRest(t *testing.T) {
	tests := []struct {
		first, rest string
		new         func() any
	}{
		{`1`, `2`, func() any { return new(udTwo) }},
		{`{"X":1}`, `{"X":2}`, func() any { return new(struct{ X udTwo }) }},
		{`[1]`, `[2]`, func() any { return new([]udTwo) }},
	}
	for _, tc := range tests {
		want := stdjson.Unmarshal([]byte(tc.first), tc.new())
		require.Error(t, want)
		rest, got := jsoncolor.Parse([]byte(tc.first+" "+tc.rest), tc.new(), 0)
		require.IsType(t, want, got, tc.first)
		require.Equal(t, want.Error(), got.Error(), tc.first)
		require.Equal(t, tc.rest, string(rest))
	}
}

// udCompactJSON's UnmarshalJSON compacts the bytes it gets in place, which
// a method may do (#152).
type udCompactJSON struct{}

func (*udCompactJSON) UnmarshalJSON(b []byte) error {
	v := jsontext.Value(b)
	return v.Compact()
}

// TestUnmarshal_UnmarshalJSONFromAfterEditingMethod: an UnmarshalJSON
// method that changes the bytes it gets doesn't change what the document
// decoder reads, which it hasn't read yet, so that the UnmarshalJSONFrom
// methods after it still read the document decoder, at their position in
// the document, as in encoding/json.
func TestUnmarshal_UnmarshalJSONFromAfterEditingMethod(t *testing.T) {
	type pair struct {
		Z udCompactJSON
		R udPos
	}
	tests := []struct {
		name string
		in   string
		new  func() any
	}{
		{"field", `{"Z": [1, 2,  3] ,"R":1}`, func() any { return new(pair) }},
		{"slice", `[{"Z":[1, 2],"R":1},{"Z":[3],"R":4},{"Z":[5 ],"R":6}]`, func() any { return new([]pair) }},
		{"far", `{"Z": [1,  2],"P":"` + strings.Repeat(" ", 70000) + `","R":1}`, func() any { return new(pair) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			want, got := tc.new(), tc.new()
			require.NoError(t, stdjson.Unmarshal([]byte(tc.in), want))
			in := []byte(tc.in)
			require.NoError(t, jsoncolor.Unmarshal(in, got))
			require.Equal(t, want, got)
			require.Equal(t, tc.in, string(in), "input changed")
		})
	}
}

// udV2Err's UnmarshalJSONFrom decodes its value into an int with json/v2,
// with json/v2's own errors, which encoding/json converts.
type udV2Err int

func (u *udV2Err) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var n int
	err := jsonv2.UnmarshalDecode(dec, &n, stdjson.ReportErrorsWithLegacySemantics(false))
	*u = udV2Err(n)
	return err
}

// TestUnmarshal_UnmarshalJSONFromFallbackErrorPath: where a method reads a
// decoder of its value alone, with the string option or through an
// interface, a json/v2 error it gets from decoding is converted at once,
// and gets the path of the value, as jsoncolor's own errors do, which is
// the path encoding/json gives it from its decoder of the document.
func TestUnmarshal_UnmarshalJSONFromFallbackErrorPath(t *testing.T) {
	type tagged struct {
		X udV2Err `json:",string"`
	}
	tests := []struct {
		name string
		new  func() any
	}{
		{"string-option", func() any { return new(tagged) }},
		{"interface", func() any { return &struct{ X any }{X: new(udV2Err)} }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var want, got *stdjson.UnmarshalTypeError
			require.ErrorAs(t, stdjson.Unmarshal([]byte(`{"X":true}`), tc.new()), &want)
			require.ErrorAs(t, jsoncolor.Unmarshal([]byte(`{"X":true}`), tc.new()), &got)
			require.Equal(t, want.Field, got.Field)
			require.Equal(t, want.Struct, got.Struct)
			require.Equal(t, want.Value, got.Value)
		})
	}
}

// Types whose marshaling methods return a *jsontext.SyntacticError, for
// TestMarshal_MethodSyntacticErrorMatchesStdlib.
type (
	mSynText   struct{}
	mSynApp    struct{}
	mSynJSON   struct{}
	mSynEOF    struct{}
	mSynIO     struct{} // a jsontext I/O error
	mSynWrapIO struct{} // a SyntacticError holding a jsontext I/O error
	mSynShared struct{} // a SyntacticError the caller keeps
	mSynFmtW   struct{} // a SyntacticError wrapped with %w, not converted
	mToNilSE   struct{} // MarshalJSONTo returning a typed-nil *SyntaxError
)

var (
	errMSynRead   = errors.New("read failed")
	mSynSharedErr = &jsontext.SyntacticError{Err: io.ErrUnexpectedEOF}
)

var mSynErr = func() error { return &jsontext.SyntacticError{ByteOffset: 3, Err: errors.New("boom")} }

func (mSynText) MarshalText() ([]byte, error)       { return nil, mSynErr() }
func (mSynApp) AppendText(b []byte) ([]byte, error) { return nil, mSynErr() }
func (mSynJSON) MarshalJSON() ([]byte, error)       { return nil, mSynErr() }
func (mSynEOF) MarshalJSON() ([]byte, error) {
	return nil, &jsontext.SyntacticError{Err: io.ErrUnexpectedEOF}
}

func (mSynIO) MarshalJSON() ([]byte, error) {
	_, err := jsontext.NewDecoder(iotest.ErrReader(errMSynRead)).ReadToken()
	return nil, err
}

func (mSynWrapIO) MarshalJSON() ([]byte, error) {
	_, ioErr := jsontext.NewDecoder(iotest.ErrReader(errMSynRead)).ReadToken()
	return nil, &jsontext.SyntacticError{ByteOffset: 2, Err: ioErr}
}

func (mSynFmtW) MarshalJSON() ([]byte, error) {
	return nil, fmt.Errorf("wrapped: %w", mSynErr())
}

func (mToNilSE) MarshalJSONTo(*jsontext.Encoder) error { return (*stdjson.SyntaxError)(nil) }

func (mSynShared) MarshalJSON() ([]byte, error) { return nil, mSynSharedErr }

// TestMarshal_MethodSyntacticErrorMatchesStdlib verifies that a
// *jsontext.SyntacticError from a marshaling method, of a value or a map
// key, is returned as Go 1.27's encoding/json returns it: converted to a
// *SyntaxError inside the *MarshalerError.
func TestMarshal_MethodSyntacticErrorMatchesStdlib(t *testing.T) {
	for _, tc := range []struct {
		name string
		v    any
	}{
		{"value_MarshalText", mSynText{}},
		{"value_AppendText", mSynApp{}},
		{"value_MarshalJSON", mSynJSON{}},
		{"value_unexpected_EOF", mSynEOF{}},
		{"value_io_error", mSynIO{}},
		{"value_syntactic_io_error", mSynWrapIO{}},
		{"value_wrapped_not_converted", mSynFmtW{}},
		{"nested", struct{ A []any }{[]any{1, mSynJSON{}}}},
		{"key_MarshalText", map[mSynText]int{{}: 1}},
		{"key_AppendText", map[mSynApp]int{{}: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want, wantErr := stdjson.Marshal(tc.v)
			got, gotErr := jsoncolor.Marshal(tc.v)
			requireSameResult(t, want, wantErr, got, gotErr)

			var wantME, gotME *stdjson.MarshalerError
			require.ErrorAs(t, wantErr, &wantME)
			require.ErrorAs(t, gotErr, &gotME)
			require.Equal(t, reflect.TypeOf(wantME.Err), reflect.TypeOf(gotME.Err))
			require.Equal(t, wantME.Err.Error(), gotME.Err.Error())

			// A colored, indented Encoder fails the same way.
			var buf bytes.Buffer
			enc := jsoncolor.NewEncoder(&buf)
			enc.SetColors(jsoncolor.DefaultColors())
			enc.SetIndent("", "  ")
			encErr := enc.Encode(tc.v)
			require.ErrorAs(t, encErr, &gotME)
			require.Equal(t, wantME.Err.Error(), gotME.Err.Error())
		})
	}

	// A nested MarshalJSONTo returning a typed-nil *SyntaxError fails as
	// in encoding/json, rather than panicking.
	_, wantErr := stdjson.Marshal([]mToNilSE{{}})
	_, gotErr := jsoncolor.Marshal([]mToNilSE{{}})
	require.Equal(t, fmt.Sprint(wantErr), fmt.Sprint(gotErr))

	// The method's error is converted in a copy: the caller's is unchanged.
	// (encoding/json changes it in place.)
	_, err := jsoncolor.Marshal(mSynShared{})
	var se *stdjson.SyntaxError
	require.ErrorAs(t, err, &se)
	require.Equal(t, io.ErrUnexpectedEOF, mSynSharedErr.Err)
}
