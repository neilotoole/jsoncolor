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
	"reflect"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/neilotoole/jsoncolor"
	"github.com/stretchr/testify/require"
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

// dDeepJSON's MarshalJSON returns n nested arrays.
type dDeepJSON int

func (d dDeepJSON) MarshalJSON() ([]byte, error) {
	return []byte(strings.Repeat("[", int(d)) + strings.Repeat("]", int(d))), nil
}

// dNode and the named map and slice types below build cycles.
type (
	dNode struct {
		Name string
		Next *dNode
	}
	dMap   map[string]any
	dSlice []any
)

// dRawJSON's MarshalJSON returns itself.
type dRawJSON string

func (d dRawJSON) MarshalJSON() ([]byte, error) { return []byte(d), nil }

// Types that refer to themselves other than through a struct.
type (
	dP *dP
	dS []dS
	dM map[string]dM
	dA [1]*dA
)

// pointerChain returns 1 behind n distinct pointers, each held by an any.
func pointerChain(n int) any {
	var v any = 1
	for range n {
		x := v
		v = &x
	}
	return v
}

// nestedArrays returns v inside n arrays.
func nestedArrays(v any, n int) any {
	for i := 0; i < n; i++ {
		v = []any{v}
	}
	return v
}

// depthCases are values at and just past encoding/json's maximum nesting
// depth of 10000, and cyclic values, which it reports once the nesting
// passes 1000 rather than recursing without end.
func depthCases() []struct {
	name string
	v    any
} {
	node := &dNode{Name: "a"}
	node.Next = &dNode{Name: "b", Next: node}
	m := dMap{}
	m["self"] = m
	s := make(dSlice, 1)
	s[0] = s
	anyMap := map[string]any{"k": nil}
	anyMap["k"] = []any{anyMap}
	shared := &dNode{Name: "shared"}

	// Cycles through pointers and interfaces alone, which open no
	// containers: encoding/json reports them past depth 1000.
	var selfAny any
	selfAny = &selfAny
	var selfP dP
	selfP = &selfP
	var pingAny, pongAny any
	pingAny, pongAny = &pongAny, &pingAny

	// Output of a method or RawMessage that is too deep after whitespace or
	// HTML characters, which encoding/json counts as they are in it.
	deep := strings.Repeat("[", 9998) + "0" + strings.Repeat("]", 9998)
	var rawPrefixed []any
	for _, prefix := range []string{`{"a":"<","b":`, `{"a":"\u003c","b":`, "{\n \"a\"  :  \"<\", \"b\" : ", "  \n"} {
		suffix := "}"
		if !strings.HasPrefix(prefix, "{") {
			suffix = ""
		}
		rawPrefixed = append(rawPrefixed,
			nestedArrays(dRawJSON(prefix+deep+suffix), 3),
			nestedArrays(stdjson.RawMessage(prefix+deep+suffix), 3))
	}

	var deepPtr *dNode
	for i := 0; i < 10000; i++ {
		deepPtr = &dNode{Next: deepPtr}
	}

	return []struct {
		name string
		v    any
	}{
		{"arrays/max", nestedArrays(1, 10000)},
		{"arrays/over", nestedArrays(1, 10001)},
		{"arrays/over_in_object", map[string]any{"a": nestedArrays(1, 10000)}},
		{"arrays/over_after_member", struct {
			A string
			B any
		}{"<x>", nestedArrays(1, 9999)}},
		{"structs/over", deepPtr},
		{"MarshalJSON/max", dDeepJSON(10000)},
		{"MarshalJSON/over", dDeepJSON(10001)},
		{"MarshalJSON/over_nested", []dDeepJSON{10000}},
		{"MarshalJSON/over_in_object", map[string]any{"x": []any{1, dDeepJSON(9999)}}},
		{"RawMessage/over", stdjson.RawMessage(strings.Repeat("[", 10001) + strings.Repeat("]", 10001))},
		{"RawMessage/over_nested", []stdjson.RawMessage{stdjson.RawMessage(strings.Repeat("[", 10000) + strings.Repeat("]", 10000))}},
		{"cycle/pointer", node},
		{"cycle/pointer_nested", map[string]any{"x": []any{node}}},
		{"cycle/map", m},
		{"cycle/slice", s},
		{"cycle/any", anyMap},
		{"shared_not_cycle", []any{shared, shared, []*dNode{shared, shared}}},
		{"cycle/pointer_only_any", nestedArrays(selfAny, 1002)},
		{"cycle/pointer_only_named", nestedArrays(selfP, 1002)},
		{"cycle/pointer_only_mutual", nestedArrays(pingAny, 1500)},
		{"cycle/pointer_only_in_map", nestedArrays(map[string]any{"x": selfAny}, 1002)},
		{"pointer_chain_not_cycle", nestedArrays(pointerChain(5000), 1002)},
		{"empty/map", nestedArrays(map[string]int{}, 10000)},
		{"empty/map_any", nestedArrays(map[string]any{}, 10000)},
		{"empty/map_int_key", nestedArrays(map[int]int{}, 10000)},
		{"empty/slice", nestedArrays([]int{}, 10000)},
		{"empty/array", nestedArrays([0]int{}, 10000)},
		{"empty/struct", nestedArrays(struct{}{}, 10000)},
		{"raw/MarshalJSON_html", rawPrefixed[0]},
		{"raw/RawMessage_html", rawPrefixed[1]},
		{"raw/MarshalJSON_escaped", rawPrefixed[2]},
		{"raw/RawMessage_escaped", rawPrefixed[3]},
		{"raw/MarshalJSON_whitespace", rawPrefixed[4]},
		{"raw/RawMessage_whitespace", rawPrefixed[5]},
		{"raw/MarshalJSON_leading_whitespace", rawPrefixed[6]},
		{"raw/RawMessage_leading_whitespace", rawPrefixed[7]},
		// Invalid output, too deep before, or after, its syntax error;
		// invalid output can be too deep in fewer than two bytes a level.
		{"raw/MarshalJSON_deep_then_invalid", []any{dRawJSON(strings.Repeat("[", 10001) + "1 2")}},
		{"raw/MarshalJSON_short_deep_then_invalid", []any{dRawJSON(strings.Repeat("[", 10000) + "1 2")}},
		{"raw/MarshalJSON_unclosed_deep", map[string]any{"a": dRawJSON(strings.Repeat("[", 10000))}},
		{"raw/MarshalJSON_invalid_then_deep", []any{dRawJSON("[1 2," + strings.Repeat("[", 10001))}},
		{"raw/RawMessage_invalid_then_deep", []any{stdjson.RawMessage(`{"a" ` + strings.Repeat("[", 10001))}},
		// The bracket that would be too deep is itself invalid where it is.
		{"raw/MarshalJSON_invalid_at_deep_literal", dRawJSON(strings.Repeat("[", 10000) + "n[" + strings.Repeat("]", 10001))},
		{"raw/MarshalJSON_invalid_at_deep_number", dRawJSON(strings.Repeat("[", 10000) + "-[")},
		{"raw/MarshalJSON_invalid_at_deep_after_value", dRawJSON(strings.Repeat("[", 10000) + "1[")},
		{"raw/MarshalJSON_invalid_at_deep_name", dRawJSON(strings.Repeat("[", 9999) + "{[")},
		{"raw/MarshalJSON_invalid_at_deep_colon", dRawJSON(strings.Repeat("[", 9999) + `{"a"[`)},
		{"raw/MarshalJSON_invalid_at_deep_nested", []any{dRawJSON(strings.Repeat("[", 9998) + "[1[")}},
		{"raw/RawMessage_invalid_at_deep_nested", map[string]any{"a": stdjson.RawMessage(strings.Repeat("[", 9999) + "n[")}},
		{"raw/MarshalJSON_valid_at_deep_value", dRawJSON(strings.Repeat("[", 9999) + `{"a":[`)},
	}
}

// TestMarshal_DepthMatchesStdlib verifies that values nested past the
// maximum depth, and cyclic values, fail as they do in encoding/json: the
// same error type and message, and for a *SyntaxError the same offset,
// through Marshal, MarshalIndent and a colored, indented Encoder.
func TestMarshal_DepthMatchesStdlib(t *testing.T) {
	for _, tc := range depthCases() {
		t.Run(tc.name, func(t *testing.T) {
			want, wantErr := stdjson.Marshal(tc.v)
			got, gotErr := jsoncolor.Marshal(tc.v)
			requireSameDepthResult(t, want, wantErr, got, gotErr)

			// Indented with a prefix only: indenting 10000 levels deep
			// would write hundreds of megabytes.
			want, wantErr = stdjson.MarshalIndent(tc.v, ">>", "")
			got, gotErr = jsoncolor.MarshalIndent(tc.v, ">>", "")
			requireSameDepthResult(t, want, wantErr, got, gotErr)

			want, wantErr = stdjson.MarshalIndent(tc.v, ">", "")
			var buf bytes.Buffer
			enc := jsoncolor.NewEncoder(&buf)
			enc.SetColors(jsoncolor.DefaultColors())
			enc.SetIndent(">", "")
			gotErr = enc.Encode(tc.v)
			got = bytes.TrimSuffix([]byte(methodANSI.ReplaceAllString(buf.String(), "")), []byte("\n"))
			requireSameDepthResult(t, want, wantErr, got, gotErr)
		})
	}
}

func requireSameDepthResult(t *testing.T, want []byte, wantErr error, got []byte, gotErr error) {
	t.Helper()
	requireSameResult(t, want, wantErr, got, gotErr)
}

// TestEncode_DepthErrorResets verifies that an Encoder that fails on a
// value nested too deeply, or a cycle, encodes the next value correctly.
func TestEncode_DepthErrorResets(t *testing.T) {
	m := dMap{}
	m["self"] = m
	for _, bad := range []any{nestedArrays(1, 10001), m} {
		var buf bytes.Buffer
		enc := jsoncolor.NewEncoder(&buf)
		enc.SetIndent("", "  ")
		require.Error(t, enc.Encode(bad))
		buf.Reset()
		require.NoError(t, enc.Encode(map[string][]int{"a": {1}}))
		require.Equal(t, "{\n  \"a\": [\n    1\n  ]\n}\n", buf.String())
	}
}

// errorsAs is errors.As, for a target of a concrete pointer type.
func errorsAs[T error](err error, target *T) bool { return errors.As(err, target) }

// TestMarshal_VeryDeepRawOutput verifies that MarshalJSON output and a
// RawMessage nested far past the maximum depth fail as in encoding/json
// rather than overflowing the stack while they are parsed, which once
// recursed once per level before the depth was checked. The stack is
// limited, so that the old code fails quickly.
func TestMarshal_VeryDeepRawOutput(t *testing.T) {
	defer debug.SetMaxStack(debug.SetMaxStack(64 << 20))
	const n = 1_000_000
	deep := strings.Repeat("[", n) + strings.Repeat("]", n)
	for _, v := range []any{dRawJSON(deep), []any{stdjson.RawMessage(deep)}} {
		want, wantErr := stdjson.Marshal(v)
		got, gotErr := jsoncolor.Marshal(v)
		requireSameResult(t, want, wantErr, got, gotErr)
	}
}

// TestMarshal_LargeArrayMapValues verifies that building the encoder for a
// map whose values are large arrays does not allocate an array, as it once
// did (twice) to learn whether the array type was pointer-shaped.
func TestMarshal_LargeArrayMapValues(t *testing.T) {
	type big struct {
		M map[string][1 << 28]byte
		P *[1 << 28]byte
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	got, err := jsoncolor.Marshal(big{})
	runtime.ReadMemStats(&after)
	require.NoError(t, err)
	require.Equal(t, `{"M":null,"P":null}`, string(got))
	require.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(64<<20))
}

// TestMarshal_RecursiveTypes verifies that types that refer to themselves
// other than through a struct (a named slice, map, array or pointer), which
// once overflowed the stack while their codec was built, encode and decode
// as in encoding/json.
func TestMarshal_RecursiveTypes(t *testing.T) {
	var p dP
	for _, v := range []any{
		dS{dS{}, nil},
		dM{"a": dM{"b": nil}},
		dA{},
		dA{&dA{}},
		dP(nil), &p,
		struct{ T dM }{dM{"x": {}}},
	} {
		want, wantErr := stdjson.Marshal(v)
		got, gotErr := jsoncolor.Marshal(v)
		requireSameResult(t, want, wantErr, got, gotErr)
	}

	for _, in := range []string{`[[],[[]],null]`, `{"a":{"b":{}},"c":null}`} {
		var wantS, gotS dS
		var wantM, gotM dM
		require.Equal(t, stdjson.Unmarshal([]byte(in), &wantS) == nil, jsoncolor.Unmarshal([]byte(in), &gotS) == nil)
		require.Equal(t, wantS, gotS)
		require.Equal(t, stdjson.Unmarshal([]byte(in), &wantM) == nil, jsoncolor.Unmarshal([]byte(in), &gotM) == nil)
		require.Equal(t, wantM, gotM)
	}
}

// TestMarshal_PointerShapedArrays verifies values whose type is an array of
// one pointer-shaped element, which an interface holds directly rather than
// by pointer, and which once crashed the encoder.
func TestMarshal_PointerShapedArrays(t *testing.T) {
	x := 7
	type onePtr struct{ P *int }
	for _, v := range []any{
		[1]*int{&x},
		[1]*int{},
		[1]onePtr{{&x}},
		[1][1]*int{{&x}},
		struct{ A [1]*int }{[1]*int{&x}},
		map[string][1]*int{"a": {&x}},
		[1]map[string]int{{"a": 1}},
		[]any{[1]*int{&x}},
	} {
		want, wantErr := stdjson.Marshal(v)
		got, gotErr := jsoncolor.Marshal(v)
		requireSameResult(t, want, wantErr, got, gotErr)

		var buf bytes.Buffer
		enc := jsoncolor.NewEncoder(&buf)
		enc.SetColors(jsoncolor.DefaultColors())
		require.NoError(t, enc.Encode(v))
		require.Equal(t, string(want)+"\n", methodANSI.ReplaceAllString(buf.String(), ""))
	}
}

// Map key types for TestUnmarshal_MapKeyMatchesStdlib.
type (
	mkStr       string
	mkInt       int
	mkTextStr   string // string kind, with UnmarshalText
	mkTextInt   int    // integer kind, with UnmarshalText
	mkJSONInt   int    // integer kind, with UnmarshalJSON only
	mkTextValue struct{ S string }
	mkStruct    struct{ A int }
	mkPtrText   struct{ S string } // UnmarshalText on the pointer
	mkBytes     []byte
	mkByte      byte
	mkTextByte  byte // with UnmarshalText
	mkJSONByte  byte // with UnmarshalJSON
)

func (b *mkTextByte) UnmarshalText([]byte) error {
	*b = 't'
	return nil
}

func (b *mkJSONByte) UnmarshalJSON([]byte) error {
	*b = 'j'
	return nil
}

func (k *mkTextStr) UnmarshalText(b []byte) error {
	*k = mkTextStr("T:" + string(b))
	return nil
}

func (k *mkTextInt) UnmarshalText(b []byte) error {
	if string(b) == "bad" {
		return errors.New("mkTextInt: bad key")
	}
	*k = mkTextInt(len(b))
	return nil
}

func (k *mkJSONInt) UnmarshalJSON([]byte) error {
	*k = 99
	return nil
}

func (k *mkTextValue) UnmarshalText(b []byte) error {
	k.S = "V:" + string(b)
	return nil
}

func (k *mkPtrText) UnmarshalText(b []byte) error {
	k.S = "P:" + string(b)
	return nil
}

// mapKeyInputs are the object names decoded as map keys, as they appear
// in the JSON text.
var mapKeyInputs = []string{
	`1`, `+1`, `01`, `-1`, `-0`, `0`, `300`, `-129`, `256`, `1e2`, `1.5`, `-1.5e-3`,
	`9223372036854775807`, `9223372036854775808`, `18446744073709551616`, `1e400`,
	`NaN`, `Inf`, `0x10`, `1_0`, ` 1`, `1 `, `null`, `true`, `false`, `a`, ``,
	`bad`, `\u0031`, `\u006eull`, `\ud800`, "\xff",
	`-9223372036854775808`, `-9223372036854775809`, `9999999999999999999`, `18446744073709551615`,
	`YWJj`, `YWJ`, `YW Jj`, `YW\nJj`, `!!!!`,
}

// TestUnmarshal_MapKeyMatchesStdlib decodes an object with one member,
// named by each of mapKeyInputs, and a few other objects and null, into an
// empty map of each key type, and requires the result encoding/json gives
// (#107): the same map, the same error type, and for an
// *UnmarshalTypeError the same Value, Type and Err. As in
// TestUnmarshal_StringOptionMatchesStdlib, its Field and Struct aren't
// compared.
func TestUnmarshal_MapKeyMatchesStdlib(t *testing.T) {
	dests := []struct {
		name string
		mk   func() any
	}{
		{"string", func() any { return &map[string]int{} }},
		{"named-string", func() any { return &map[mkStr]int{} }},
		{"number", func() any { return &map[stdjson.Number]int{} }},
		{"int", func() any { return &map[int]int{} }},
		{"int8", func() any { return &map[int8]int{} }},
		{"int64", func() any { return &map[int64]int{} }},
		{"uint", func() any { return &map[uint]int{} }},
		{"uint8", func() any { return &map[uint8]int{} }},
		{"uintptr", func() any { return &map[uintptr]int{} }},
		{"named-int", func() any { return &map[mkInt]int{} }},
		{"float32", func() any { return &map[float32]int{} }},
		{"float64", func() any { return &map[float64]int{} }},
		{"bool", func() any { return &map[bool]int{} }},
		{"complex128", func() any { return &map[complex128]int{} }},
		{"any", func() any { return &map[any]int{} }},
		{"stringer", func() any { return &map[fmt.Stringer]int{} }},
		{"string-pointer", func() any { return &map[*string]int{} }},
		{"int-pointer", func() any { return &map[*int]int{} }},
		{"float64-pointer", func() any { return &map[*float64]int{} }},
		{"any-pointer", func() any { return &map[*any]int{} }},
		{"int-pointer-pointer", func() any { return &map[**int]int{} }},
		{"text-string", func() any { return &map[mkTextStr]int{} }},
		{"text-int", func() any { return &map[mkTextInt]int{} }},
		{"text-int-pointer", func() any { return &map[*mkTextInt]int{} }},
		{"json-int", func() any { return &map[mkJSONInt]int{} }},
		{"text-struct", func() any { return &map[mkTextValue]int{} }},
		{"text-struct-pointer", func() any { return &map[*mkPtrText]int{} }},
		{"struct", func() any { return &map[mkStruct]int{} }},
		{"bytes-pointer", func() any { return &map[*[]byte]int{} }},
		{"bytes-pointer-pointer", func() any { return &map[**[]byte]int{} }},
		{"named-bytes-pointer", func() any { return &map[*mkBytes]int{} }},
		{"named-byte-slice-pointer", func() any { return &map[*[]mkByte]int{} }},
		{"text-byte-slice-pointer", func() any { return &map[*[]mkTextByte]int{} }},
		{"json-byte-slice-pointer", func() any { return &map[*[]mkJSONByte]int{} }},
		{"raw-message-pointer", func() any { return &map[*stdjson.RawMessage]int{} }},
		{"byte-array", func() any { return &map[[3]byte]int{} }},
		{"byte-array-pointer", func() any { return &map[*[3]byte]int{} }},
		{"array", func() any { return &map[[2]int]int{} }},
	}
	docs := []string{`{}`, `null`, `{"1":1,"2":2}`, `{"1":1,"01":2}`, `{"a":1,"b":2}`}
	for _, in := range mapKeyInputs {
		docs = append(docs, `{"`+in+`":1}`)
	}
	for _, dst := range dests {
		for _, doc := range docs {
			t.Run(dst.name+"/"+doc, func(t *testing.T) {
				doc := []byte(doc)
				want, got := dst.mk(), dst.mk()
				wantErr := stdjson.Unmarshal(doc, want)
				gotErr := jsoncolor.Unmarshal(doc, got)
				require.Equal(t, showMap(want), showMap(got), "map")
				requireSameMapKeyError(t, wantErr, gotErr)
			})
		}
	}
}

// showMap formats the map v points to, with its keys sorted, following
// pointers in its keys.
func showMap(v any) string {
	m := reflect.ValueOf(v).Elem()
	if m.IsNil() {
		return "nil"
	}
	var entries []string
	for it := m.MapRange(); it.Next(); {
		k := it.Key()
		var s string
		for k.Kind() == reflect.Pointer || k.Kind() == reflect.Interface {
			if k.IsNil() {
				s += "nil"
				break
			}
			if k.Kind() == reflect.Pointer {
				s += "&"
			} else {
				s += fmt.Sprintf("(%v)", k.Elem().Type())
			}
			k = k.Elem()
		}
		if k.IsValid() && (k.Kind() != reflect.Pointer && k.Kind() != reflect.Interface) {
			s += fmt.Sprintf("%#v", k.Interface())
		}
		entries = append(entries, s+": "+fmt.Sprint(it.Value().Interface()))
	}
	slices.Sort(entries)
	return "{" + strings.Join(entries, ", ") + "}"
}

// requireSameMapKeyError requires got to be the error want is, as
// TestUnmarshal_MapKeyMatchesStdlib describes.
func requireSameMapKeyError(t *testing.T, want, got error) {
	t.Helper()
	if want == nil {
		require.NoError(t, got)
		return
	}
	require.Error(t, got, "encoding/json: %v", want)
	require.IsType(t, want, got, "encoding/json: %v; jsoncolor: %v", want, got)
	var wantTE, gotTE *stdjson.UnmarshalTypeError
	if !errors.As(want, &wantTE) {
		return
	}
	require.ErrorAs(t, got, &gotTE)
	require.Equal(t, wantTE.Value, gotTE.Value, "Value")
	require.Equal(t, wantTE.Type, gotTE.Type, "Type")
	require.Equal(t, wantTE.Err == nil, gotTE.Err == nil, "Err: %v", wantTE.Err)
	if wantTE.Err != nil {
		require.Equal(t, wantTE.Err.Error(), gotTE.Err.Error(), "Err")
	}
	require.Equal(t, errors.Is(want, strconv.ErrSyntax), errors.Is(got, strconv.ErrSyntax), "strconv.ErrSyntax")
}

// TestMarshal_UnsupportedFloatKey checks that the *UnsupportedValueError
// for a NaN or infinite map key holds the key in its own type, as
// encoding/json does (see TestMarshal_UnsupportedFloatValue). Without the
// jsonv2 experiment, encoding/json doesn't accept float keys at all.
func TestMarshal_UnsupportedFloatKey(t *testing.T) {
	for _, v := range []any{
		map[float32]int{float32(math.NaN()): 1},
		map[namedFloat64]int{namedFloat64(math.Inf(1)): 1},
		map[any]int{float32(math.NaN()): 1},
		map[any]int{namedFloat32(math.Inf(-1)): 1},
	} {
		t.Run(fmt.Sprintf("%T", v), func(t *testing.T) {
			_, wantErr := stdjson.Marshal(v)
			_, err := jsoncolor.Marshal(v)
			var want, got *stdjson.UnsupportedValueError
			require.True(t, errors.As(wantErr, &want), "%v", wantErr)
			require.ErrorAs(t, err, &got)
			require.Equal(t, want.Str, got.Str)
			require.Equal(t, want.Value.Type(), got.Value.Type())
		})
	}
}

// These tests compare jsoncolor with encoding/json as of Go 1.27, whose
// escaping they pin; under GOEXPERIMENT=nojsonv2, encoding/json is the older
// implementation, which spells some escapes differently, and they are not
// built.

// stringEscapeInputs returns strings that place every single byte value, and
// a selection of multibyte runes, at every position of an ASCII base string,
// so that escaping is exercised at every alignment an 8-byte scanner can see.
// Plain strings of every length up to 24 are included as well.
func stringEscapeInputs() []string {
	const base = "abcdefghijklmnopq" // 17 bytes: two full 8-byte chunks and a tail

	inserts := make([]string, 0, 256+8)
	for c := 0; c < 256; c++ {
		inserts = append(inserts, string([]byte{byte(c)}))
	}
	inserts = append(inserts,
		"é", "日", " ", " ", "😀", "\xc3", "\xe6\x97", "\xf0\x9f\x98",
	)

	var inputs []string
	for _, ins := range inserts {
		for pos := 0; pos <= len(base); pos++ {
			inputs = append(inputs, base[:pos]+ins+base[pos:])
		}
	}
	for n := 0; n <= 24; n++ {
		inputs = append(inputs, strings.Repeat("x", n))
	}
	inputs = append(inputs,
		`"`, `\`, "\"\"\"\"\"\"\"\"\"", "<<<<<<<<>>>>>>>>&&&&&&&&",
		"\x00\x01\x02\x03\x04\x05\x06\x07\x08\x09\x0a\x0b\x0c\x0d\x0e\x0f",
		"tab\there\nnewline\rcr\bbs\fff",
	)
	return inputs
}

// TestEncode_StringEscapesMatchStdlib verifies that every string in
// stringEscapeInputs encodes byte-for-byte as encoding/json encodes it, both
// with HTML escaping (Marshal) and without (Append with no flags).
func TestEncode_StringEscapesMatchStdlib(t *testing.T) {
	for i, s := range stringEscapeInputs() {
		t.Run(fmt.Sprintf("%d_%q", i, s), func(t *testing.T) {
			want, err := stdjson.Marshal(s)
			require.NoError(t, err)
			got, err := jsoncolor.Marshal(s)
			require.NoError(t, err)
			require.Equal(t, string(want), string(got), "with EscapeHTML")

			buf := &bytes.Buffer{}
			enc := stdjson.NewEncoder(buf)
			enc.SetEscapeHTML(false)
			require.NoError(t, enc.Encode(s))
			want = bytes.TrimSuffix(buf.Bytes(), []byte{'\n'})

			got, err = jsoncolor.Append(nil, s, 0, nil, nil)
			require.NoError(t, err)
			require.Equal(t, string(want), string(got), "without EscapeHTML")
		})
	}
}

// ubmFrom has json/v2's UnmarshalJSONFrom method, which only reads its
// value, so that a benchmark measures the call.
type ubmFrom struct{ N int }

func (u *ubmFrom) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	v, err := dec.ReadValue()
	u.N = len(v)
	return err
}

// BenchmarkUnmarshalJSONFrom measures values decoded through
// UnmarshalJSONFrom, against encoding/json: 100 slice elements, numbers,
// objects, or strings of 100 bytes.
func BenchmarkUnmarshalJSONFrom(b *testing.B) {
	var nums, objs, strs []string
	for i := range 100 {
		nums = append(nums, strconv.Itoa(i))
		objs = append(objs, `{"a":`+strconv.Itoa(i)+`,"b":"s`+strconv.Itoa(i)+`"}`)
		strs = append(strs, `"`+strings.Repeat("s", 98)+`"`)
	}
	inputs := []struct {
		name string
		in   []byte
	}{
		{"numbers", []byte("[" + strings.Join(nums, ",") + "]")},
		{"objects", []byte("[" + strings.Join(objs, ",") + "]")},
		{"long-strings", []byte("[" + strings.Join(strs, ",") + "]")},
	}
	for _, in := range inputs {
		for _, lib := range []struct {
			name      string
			unmarshal func([]byte, any) error
		}{
			{"jsoncolor", jsoncolor.Unmarshal},
			{"stdlib", stdjson.Unmarshal},
		} {
			b.Run(in.name+"/"+lib.name, func(b *testing.B) {
				b.ReportAllocs()
				var v []ubmFrom
				for b.Loop() {
					if err := lib.unmarshal(in.in, &v); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// ubmItem is a struct without methods, of which BenchmarkUnmarshalJSONFromSparse
// decodes many before a value with UnmarshalJSONFrom.
type ubmItem struct {
	ID   int
	Name string
	Tags []string
	Vals []float64
}

// BenchmarkUnmarshalJSONFromSparse measures a document with one value
// decoded through UnmarshalJSONFrom, after 1,000 objects that aren't,
// against encoding/json, and the same document without the value.
func BenchmarkUnmarshalJSONFromSparse(b *testing.B) {
	var sb strings.Builder
	sb.WriteString(`{"Items":[`)
	for i := range 1000 {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(`{"ID":` + strconv.Itoa(i) + `,"Name":"item ` + strconv.Itoa(i) +
			`","Tags":["a","bb","ccc"],"Vals":[1.5,2.25,3e5,-4]}`)
	}
	sb.WriteString(`]`)
	plain := []byte(sb.String() + `}`)
	withFrom := []byte(sb.String() + `,"M":{"x":[1,2,3]}}`)
	type doc struct {
		Items []ubmItem
		M     *ubmFrom
	}
	for _, in := range []struct {
		name string
		in   []byte
	}{{"method-at-end", withFrom}, {"no-method", plain}} {
		for _, lib := range []struct {
			name      string
			unmarshal func([]byte, any) error
		}{
			{"jsoncolor", jsoncolor.Unmarshal},
			{"stdlib", stdjson.Unmarshal},
		} {
			b.Run(in.name+"/"+lib.name, func(b *testing.B) {
				b.SetBytes(int64(len(in.in)))
				b.ReportAllocs()
				for b.Loop() {
					var d doc
					if err := lib.unmarshal(in.in, &d); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
