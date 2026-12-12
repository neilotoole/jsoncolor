//go:build goexperiment.jsonv2

package jsoncolor_test

import (
	"bytes"
	"encoding"
	stdjson "encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// Types for TestMarshal_MapKeysMatchStdlib.
type (
	kJSONInt       int    // MarshalJSON, never used for a key
	kPtrText       string // string kind with pointer-receiver MarshalText
	kNilText       struct{}
	kValText       struct{ A int }
	kPtrStructText struct{ A int }
	kErrText       struct{}
	kInner         struct{ M map[bool]int }
	kAny           interface{} // an empty interface that is not any
	kBytes         []byte
	kByte          byte
	kTextByte      byte   // a byte type with MarshalText
	kPtrTextByte   byte   // pointer-receiver MarshalText
	kAppendByte    byte   // AppendText
	kJSONByte      byte   // MarshalJSON
	kToByte        byte   // MarshalJSONTo
	kUnTextByte    byte   // UnmarshalText only, which doesn't count
	kBytesText     []byte // a byte slice type with MarshalText
	kBytesPtrText  []byte // pointer-receiver MarshalText
	kBytesPtrJSON  []byte // pointer-receiver MarshalJSON, never used for a key
	kTextIface     interface{ MarshalText() ([]byte, error) }
)

func (kJSONInt) MarshalJSON() ([]byte, error) { return []byte(`"J"`), nil }

func (s *kPtrText) MarshalText() ([]byte, error) { return []byte("P:" + string(*s)), nil }

func (k *kNilText) MarshalText() ([]byte, error) {
	if k == nil {
		return []byte("nilrecv"), nil
	}
	return []byte("x"), nil
}

func (k kValText) MarshalText() ([]byte, error) { return []byte(fmt.Sprint("t", k.A)), nil }

func (k *kPtrStructText) MarshalText() ([]byte, error) { return []byte(fmt.Sprint("pt", k.A)), nil }

func (kErrText) MarshalText() ([]byte, error) { return nil, errors.New("boom") }

func (kTextByte) MarshalText() ([]byte, error) { return []byte("b"), nil }

func (kBytesText) MarshalText() ([]byte, error) { return []byte("bt"), nil }

func (*kPtrTextByte) MarshalText() ([]byte, error) { return []byte("b"), nil }

func (kAppendByte) AppendText(b []byte) ([]byte, error) { return append(b, 'b'), nil }

func (kJSONByte) MarshalJSON() ([]byte, error) { return []byte(`"b"`), nil }

func (kToByte) MarshalJSONTo(enc *jsontext.Encoder) error {
	return enc.WriteToken(jsontext.String("b"))
}

func (*kUnTextByte) UnmarshalText([]byte) error { return nil }

func (*kBytesPtrText) MarshalText() ([]byte, error) { return []byte("spt"), nil }

func (*kBytesPtrJSON) MarshalJSON() ([]byte, error) { return []byte(`"spj"`), nil }

// mapKeyCases are the map key kinds whose encoding Go 1.27 defines, with
// values that make it fail in each way it can, nested in each kind of
// container, so that the JSON pointer and offset in its messages are
// exercised too.
func mapKeyCases() []struct {
	name string
	v    any
} {
	one := 1
	raw := kPtrText("raw")

	// Byte slices, reached through pointer or interface keys: encoding/json
	// names them in base64, as it writes a []byte value.
	hi, abc, empty, nilBytes := []byte("hi"), []byte("\xfb\xff?>"), []byte{}, []byte(nil)
	namedBytes := kBytes("hi")
	namedElem := []kByte{'h', 'i'}
	textElem := []kTextByte{'h', 'i'}
	textBytes := kBytesText("hi")
	byteArray := [2]byte{'h', 'i'}
	ptrTextElem := []kPtrTextByte{'h', 'i'}
	appendElem := []kAppendByte{'h', 'i'}
	jsonElem := []kJSONByte{'h', 'i'}
	toElem := []kToByte{'h', 'i'}
	unTextElem := []kUnTextByte{'h', 'i'}
	bytesPtrText := kBytesPtrText("hi")
	bytesPtrJSON := kBytesPtrJSON("hi")
	hiPtr := &hi

	// A pointer long enough for encoding/json to truncate in the message.
	long := map[string]any{}
	cur := long
	for i := 0; i < 30; i++ {
		next := map[string]any{}
		cur[fmt.Sprintf("key%02d/~x", i)] = next
		cur = next
	}
	cur["z"] = map[bool]int{true: 1}

	return []struct {
		name string
		v    any
	}{
		{"bool/top", map[bool]int{true: 1}},
		{"bool/in_struct", struct{ M map[bool]int }{map[bool]int{true: 1}}},
		{"bool/after_field", struct {
			A string
			M map[bool]int
		}{"<x>", map[bool]int{true: 1}}},
		{"bool/in_slice", []any{1, map[bool]int{true: 1}}},
		{"bool/in_map_escaped", map[string]map[bool]int{"a/b~c": {true: 1}}},
		{"bool/in_map_any", map[string]any{"x": 1, "y": map[bool]int{true: 1}}},
		{"bool/deep", []kInner{{}, {M: map[bool]int{false: 1}}}},
		{"bool/in_ptr", &struct{ M map[bool]int }{map[bool]int{true: 1}}},
		{"bool/in_iface", struct{ A any }{map[bool]int{true: 1}}},
		{"bool/in_int_key_map", map[int]any{7: map[bool]int{true: 1}}},
		{"bool/in_uint_key_map", map[uintptr]any{7: map[bool]int{true: 1}}},
		{"bool/in_text_key_map", map[kValText]any{{3}: map[bool]int{true: 1}}},
		{"bool/in_array", [2][]map[bool]int{{}, {{true: 1}}}},
		{"bool/long_pointer", long},
		{"bool/after_html", struct {
			A string
			M map[bool]int
		}{"<>&", map[bool]int{true: 1}}},
		{"bool/after_map", struct {
			A map[string]int
			M map[bool]int
		}{map[string]int{"z": 1, "y": 2}, map[bool]int{true: 1}}},
		{"bool/after_raw", struct {
			R stdjson.RawMessage
			M map[bool]int
		}{stdjson.RawMessage(`{ "a" : [1, 2] }`), map[bool]int{true: 1}}},
		{"bool/empty", map[bool]int{}},
		{"bool/nil", map[bool]int(nil)},
		{"array", map[[2]int]int{{1, 2}: 1}},
		{"struct", map[struct{ A int }]int{{1}: 1}},
		{"any/nil", map[any]int{nil: 1}},
		{"any/strings", map[any]int{"a": 1, "b": 2}},
		{"any/numbers", map[any]int{1: 1, "a": 2, int8(3): 3, float32(1.5): 4}},
		{"any/float64", map[any]int{1.5: 3}},
		{"any/float64_inf", map[any]int{math.Inf(1): 3}},
		{"any/bool", map[any]int{true: 3}},
		{"any/text", map[any]int{kValText{1}: 1, &kPtrStructText{2}: 2}},
		{"any/text_unaddressable", map[any]int{kPtrStructText{3}: 3}},
		{"any/nil_pointer", map[any]int{(*int)(nil): 1}},
		{"any/pointer", map[any]int{&one: 1}},
		{"any_named/float64", map[kAny]int{1.5: 1, 2: 2}},
		{"any_named/bool", map[kAny]int{true: 1}},
		{"ptr/int", map[*int]int{&one: 1}},
		{"ptr/int_nil", map[*int]int{nil: 1}},
		{"ptr/int_MarshalJSON", map[*kJSONInt]int{new(kJSONInt): 1}},
		{"ptr/string_kind_text", map[*kPtrText]int{&raw: 1}},
		{"ptr/string_kind_text_nil", map[*kPtrText]int{nil: 1}},
		{"ptr/struct_text", map[*kPtrStructText]int{{4}: 1, nil: 2}},
		{"ptr/struct", map[*struct{ A int }]int{{1}: 1}},
		{"ptr/bytes", map[*[]byte]int{&hi: 1}},
		{"ptr/bytes_sorted", map[*[]byte]int{&hi: 1, &abc: 2, &empty: 3}},
		{"ptr/bytes_nil_slice", map[*[]byte]int{&nilBytes: 1}},
		{"ptr/bytes_nil", map[*[]byte]int{nil: 1}},
		{"ptr/bytes_empty_map", map[*[]byte]int{}},
		{"ptr/bytes_named", map[*kBytes]int{&namedBytes: 1}},
		{"ptr/bytes_named_elem", map[*[]kByte]int{&namedElem: 1}},
		{"ptr/bytes_text_elem", map[*[]kTextByte]int{&textElem: 1}},
		{"ptr/bytes_text", map[*kBytesText]int{&textBytes: 1}},
		{"ptr/bytes_ptr_text_elem", map[*[]kPtrTextByte]int{&ptrTextElem: 1}},
		{"ptr/bytes_append_elem", map[*[]kAppendByte]int{&appendElem: 1}},
		{"ptr/bytes_json_elem", map[*[]kJSONByte]int{&jsonElem: 1}},
		{"ptr/bytes_to_elem", map[*[]kToByte]int{&toElem: 1}},
		{"ptr/bytes_untext_elem", map[*[]kUnTextByte]int{&unTextElem: 1}},
		{"ptr/bytes_ptr_text", map[*kBytesPtrText]int{&bytesPtrText: 1}},
		{"ptr/bytes_ptr_json", map[*kBytesPtrJSON]int{&bytesPtrJSON: 1}},
		{"ptr/ptr_bytes", map[**[]byte]int{&hiPtr: 1}},
		{"ptr/byte_array", map[*[2]byte]int{&byteArray: 1}},
		{"ptr/bytes_nested", struct{ M map[*[]byte]int }{map[*[]byte]int{&hi: 1}}},
		{"any/bytes", map[any]int{&hi: 1, "x": 2}},
		{"any/bytes_nil_slice", map[any]int{&nilBytes: 1}},
		{"any_named/bytes", map[kAny]int{&hi: 1}},
		{"iface/bytes_ptr_text", map[kTextIface]int{&bytesPtrText: 1}},
		{"iface/nil_pointer", map[encoding.TextMarshaler]int{(*kNilText)(nil): 1}},
		{"iface/text", map[encoding.TextMarshaler]int{kValText{1}: 1, &kPtrStructText{2}: 2}},
		{"iface/nil", map[encoding.TextMarshaler]int{nil: 1}},
		{"float64", map[float64]int{1.5: 1, 0.000001: 2, 1e21: 3, math.Copysign(0, -1): 4, -2: 5}},
		{"float32", map[float32]int{0.1: 1, 3: 2}},
		{"float/inf", map[float64]int{math.Inf(1): 1}},
		{"float/nan_nested", struct{ M map[float64]int }{map[float64]int{math.NaN(): 1}}},
		{"float/neg_inf_nested", []map[float64]int{{math.Inf(-1): 1}}},
		{"complex", map[complex128]int{1: 1}},
		{"complex/empty", map[complex128]int{}},
		{"complex/nested", struct{ M map[complex128]int }{map[complex128]int{1: 1}}},
		{"chan", map[chan int]int{make(chan int): 1}},
		{"chan/empty", map[chan int]int{}},
		{"uintptr", map[uintptr]int{7: 1}},
		{"text_error_nested", struct{ M map[kErrText]int }{map[kErrText]int{{}: 1}}},
	}
}

// TestMarshal_MapKeysMatchStdlib verifies that map keys of every kind encode
// as encoding/json encodes them, and fail as it fails: the same error type
// and message, including the JSON pointer and output offset, through
// Marshal, MarshalIndent and a colored, indented Encoder.
func TestMarshal_MapKeysMatchStdlib(t *testing.T) {
	for _, tc := range mapKeyCases() {
		t.Run(tc.name, func(t *testing.T) {
			want, wantErr := stdjson.Marshal(tc.v)
			got, gotErr := jsoncolor.Marshal(tc.v)
			requireSameResult(t, want, wantErr, got, gotErr)

			// Prefixes and indents that are not whitespace, and that begin
			// as the tokens after them do.
			for _, pi := range [][2]string{{">>", "\t"}, {"", `"`}, {"]", "{"}, {"}", "["}} {
				want, wantErr = stdjson.MarshalIndent(tc.v, pi[0], pi[1])
				got, gotErr = jsoncolor.MarshalIndent(tc.v, pi[0], pi[1])
				requireSameResult(t, want, wantErr, got, gotErr)
			}

			want, wantErr = stdjson.MarshalIndent(tc.v, "", "  ")
			var buf bytes.Buffer
			enc := jsoncolor.NewEncoder(&buf)
			enc.SetColors(jsoncolor.DefaultColors())
			enc.SetIndent("", "  ")
			gotErr = enc.Encode(tc.v)
			got = bytes.TrimSuffix([]byte(methodANSI.ReplaceAllString(buf.String(), "")), []byte("\n"))
			requireSameResult(t, want, wantErr, got, gotErr)
		})
	}
}

// TestDecode_MapKeys verifies decoding of the key types whose decoding the
// encoder changes touched: integer keys whose type has UnmarshalJSON, which
// encoding/json does not use for keys, and pointer keys whose target has
// UnmarshalText.
func TestDecode_MapKeys(t *testing.T) {
	t.Run("int_UnmarshalJSON", func(t *testing.T) {
		const in = `{"1":"a","-2":"b"}`
		var want, got map[kUnJSONInt]string
		require.NoError(t, stdjson.Unmarshal([]byte(in), &want))
		require.NoError(t, jsoncolor.Unmarshal([]byte(in), &got))
		require.Equal(t, want, got)
	})

	// A key's UnmarshalText error, which a decoder that stops there once
	// replaced with a syntax error about the rest of the input. A real
	// syntax error later in the input still comes first.
	t.Run("UnmarshalText_error", func(t *testing.T) {
		for _, in := range []string{`{"bad":1}`, `{"a":1,"bad":2}`, `{"bad":1} x`} {
			var wantV, gotV map[kUnTextErr]int
			requireSameDecodeError(t, stdjson.Unmarshal([]byte(in), &wantV), jsoncolor.Unmarshal([]byte(in), &gotV))
			var wantP, gotP map[*kUnTextErr]int
			requireSameDecodeError(t, stdjson.Unmarshal([]byte(in), &wantP), jsoncolor.Unmarshal([]byte(in), &gotP))
		}
	})

	t.Run("ptr_UnmarshalText", func(t *testing.T) {
		const in = `{"x":1}`
		var want, got map[*kUnText]int
		require.NoError(t, stdjson.Unmarshal([]byte(in), &want))
		require.NoError(t, jsoncolor.Unmarshal([]byte(in), &got))
		require.Len(t, got, 1)
		for k, v := range got {
			require.Equal(t, kUnText("U:x"), *k)
			require.Equal(t, 1, v)
		}
		for k := range want {
			require.Equal(t, kUnText("U:x"), *k)
		}
	})
}

type (
	kUnJSONInt int
	kUnText    string
	kUnTextErr string
)

func (k *kUnTextErr) UnmarshalText(b []byte) error {
	if string(b) == "bad" {
		return errors.New("bad key")
	}
	*k = kUnTextErr(b)
	return nil
}

// requireSameDecodeError requires that jsoncolor fails as encoding/json
// does: with the same message, and for a *SyntaxError the same offset.
func requireSameDecodeError(t *testing.T, wantErr, gotErr error) {
	t.Helper()
	require.Equal(t, wantErr == nil, gotErr == nil, "want %v, got %v", wantErr, gotErr)
	if wantErr == nil {
		return
	}
	require.EqualError(t, gotErr, wantErr.Error())
	var wantSE, gotSE *stdjson.SyntaxError
	if errorsAs(wantErr, &wantSE) {
		require.True(t, errorsAs(gotErr, &gotSE), "got %T %v, want a *SyntaxError", gotErr, gotErr)
		require.Equal(t, wantSE.Offset, gotSE.Offset, "SyntaxError.Offset")
	}
}

func (k *kUnJSONInt) UnmarshalJSON([]byte) error { *k = 99; return nil }

func (k *kUnText) UnmarshalText(b []byte) error { *k = kUnText("U:" + string(b)); return nil }

// TestEncode_StringOptionColor verifies that a field with the "string"
// option, and an integer map key, are colored as a whole when colors are
// enabled, rather than having their color codes escaped into the string,
// and that the colored output, with the codes stripped, is the uncolored
// output (#94). A nil pointer with the option is null, as in encoding/json.
func TestEncode_StringOptionColor(t *testing.T) {
	n, f, b, s := 7, 1.5, true, "x"
	v := struct {
		M  int            `json:"m,string"`
		F  float64        `json:"f,string"`
		B  bool           `json:"b,string"`
		S  string         `json:"s,string"`
		PM *int           `json:"pm,string"`
		PF *float64       `json:"pf,string"`
		PB *bool          `json:"pb,string"`
		PS *string        `json:"ps,string"`
		NM *int           `json:"nm,string"`
		NS *string        `json:"ns,string"`
		K  map[int]string `json:"k"`
		U  map[uint8]int  `json:"u"`
	}{7, 1.5, true, "x", &n, &f, &b, &s, nil, nil, map[int]string{-3: "a"}, map[uint8]int{4: 1}}

	want, err := stdjson.Marshal(v)
	require.NoError(t, err)
	got, err := jsoncolor.Marshal(v)
	require.NoError(t, err)
	require.Equal(t, string(want), string(got))

	clrs := jsoncolor.DefaultColors()
	var buf bytes.Buffer
	enc := jsoncolor.NewEncoder(&buf)
	enc.SetColors(clrs)
	require.NoError(t, enc.Encode(v))
	out := buf.String()
	require.NotContains(t, out, `\u001b`)
	require.Equal(t, string(want), strings.TrimSuffix(methodANSI.ReplaceAllString(out, ""), "\n"))

	reset := "\x1b[0m"
	for _, member := range []string{
		string(clrs.Number) + `"7"` + reset,
		string(clrs.Number) + `"1.5"` + reset,
		string(clrs.Bool) + `"true"` + reset,
		string(clrs.String) + `"\"x\""` + reset,
		string(clrs.Null) + `null` + reset,
		string(clrs.Key) + `"-3"` + reset,
		string(clrs.Key) + `"4"` + reset,
	} {
		require.Contains(t, out, member)
	}
}
