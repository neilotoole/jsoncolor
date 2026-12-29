package jsoncolor_test

import (
	"bytes"
	"encoding"
	stdjson "encoding/json"
	"errors"
	"fmt"
	"io/ioutil"
	"math"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/neilotoole/jsoncolor"
	"github.com/neilotoole/jsoncolor/colors"
	"github.com/segmentio/encoding/json"
	"github.com/stretchr/testify/require"
)

// TestPackageDropIn checks that jsoncolor satisfies basic requirements
// to be a drop-in for encoding/json.
func TestPackageDropIn(t *testing.T) {
	// Verify encoding/json types exists
	var (
		_ = jsoncolor.Decoder{}
		_ = jsoncolor.Delim(0)
		_ = jsoncolor.Encoder{}
		_ = jsoncolor.InvalidUnmarshalError{}
		_ = jsoncolor.Marshaler(nil)
		_ = jsoncolor.MarshalerError{}
		_ = jsoncolor.Number("0")
		_ = jsoncolor.RawMessage{}
		_ = jsoncolor.SyntaxError{}
		_ = jsoncolor.Token(nil)
		_ = jsoncolor.UnmarshalTypeError{}
		_ = jsoncolor.Unmarshaler(nil)
		_ = jsoncolor.UnsupportedTypeError{}
		_ = jsoncolor.UnsupportedValueError{}
	)

	const prefix, indent = "", "  "

	testCases := []string{"testdata/sakila_actor.json", "testdata/sakila_payment.json"}
	for _, tc := range testCases {
		tc := tc
		t.Run(tc, func(t *testing.T) {
			b, readErr := ioutil.ReadFile(tc)
			require.NoError(t, readErr)

			// Test json.Valid equivalence
			fv1, fv2 := json.Valid, jsoncolor.Valid
			require.Equal(t, fv1(b), fv2(b))

			// Test json.Unmarshal equivalence
			fu1, fu2 := json.Unmarshal, jsoncolor.Unmarshal
			var m1, m2 interface{}
			err1, err2 := fu1(b, &m1), fu2(b, &m2)
			require.NoError(t, err1)
			require.NoError(t, err2)
			require.EqualValues(t, m1, m2)

			// Test json.Marshal equivalence
			fm1, fm2 := json.Marshal, jsoncolor.Marshal
			gotMarshalB1, err1 := fm1(m1)
			require.NoError(t, err1)
			gotMarshalB2, err2 := fm2(m1)
			require.NoError(t, err2)
			require.Equal(t, gotMarshalB1, gotMarshalB2)

			// Test json.MarshalIndent equivalence
			fmi1, fmi2 := json.MarshalIndent, jsoncolor.MarshalIndent
			gotMarshallIndentB1, err1 := fmi1(m1, prefix, indent)
			require.NoError(t, err1)
			gotMarshalIndentB2, err2 := fmi2(m1, prefix, indent)
			require.NoError(t, err2)
			require.Equal(t, gotMarshallIndentB1, gotMarshalIndentB2)

			// Test json.Compact equivalence
			fc1, fc2 := json.Compact, jsoncolor.Compact
			buf1, buf2 := &bytes.Buffer{}, &bytes.Buffer{}
			err1 = fc1(buf1, gotMarshallIndentB1)
			require.NoError(t, err1)
			err2 = fc2(buf2, gotMarshalIndentB2)
			require.NoError(t, err2)
			require.Equal(t, buf1.Bytes(), buf2.Bytes())
			// Double-check
			require.Equal(t, buf1.Bytes(), gotMarshalB1)
			require.Equal(t, buf2.Bytes(), gotMarshalB2)
			buf1.Reset()
			buf2.Reset()

			// Test json.Indent equivalence
			fi1, fi2 := json.Indent, jsoncolor.Indent
			err1 = fi1(buf1, gotMarshalB1, prefix, indent)
			require.NoError(t, err1)
			err2 = fi2(buf2, gotMarshalB2, prefix, indent)
			require.NoError(t, err2)
			require.Equal(t, buf1.Bytes(), buf2.Bytes())
			buf1.Reset()
			buf2.Reset()

			// Test json.HTMLEscape equivalence
			fh1, fh2 := json.HTMLEscape, jsoncolor.HTMLEscape
			fh1(buf1, gotMarshalB1)
			fh2(buf2, gotMarshalB2)
			require.Equal(t, buf1.Bytes(), buf2.Bytes())
		})
	}
}

func TestEncode(t *testing.T) {
	testCases := []struct {
		name    string
		pretty  bool
		color   bool
		sortMap bool
		v       interface{}
		want    string
	}{
		{name: "nil", pretty: false, v: nil, want: "null\n"},
		{name: "slice_empty", pretty: true, v: []int{}, want: "[]\n"},
		{name: "slice_1_pretty", pretty: true, v: []interface{}{1}, want: "[\n  1\n]\n"},
		{name: "slice_1_no_pretty", v: []interface{}{1}, want: "[1]\n"},
		{name: "slice_2_pretty", pretty: true, v: []interface{}{1, true}, want: "[\n  1,\n  true\n]\n"},
		{name: "slice_2_no_pretty", v: []interface{}{1, true}, want: "[1,true]\n"},
		{name: "map_int_empty", pretty: true, v: map[string]int{}, want: "{}\n"},
		{name: "map_interface_empty", pretty: true, v: map[string]interface{}{}, want: "{}\n"},
		{name: "map_interface_empty_sorted", pretty: true, sortMap: true, v: map[string]interface{}{}, want: "{}\n"},
		{name: "map_1_pretty", pretty: true, sortMap: true, v: map[string]interface{}{"one": 1}, want: "{\n  \"one\": 1\n}\n"},
		{name: "map_1_no_pretty", sortMap: true, v: map[string]interface{}{"one": 1}, want: "{\"one\":1}\n"},
		{name: "map_2_pretty", pretty: true, sortMap: true, v: map[string]interface{}{"one": 1, "two": 2}, want: "{\n  \"one\": 1,\n  \"two\": 2\n}\n"},
		{name: "map_2_no_pretty", sortMap: true, v: map[string]interface{}{"one": 1, "two": 2}, want: "{\"one\":1,\"two\":2}\n"},
		{name: "tinystruct", pretty: true, v: TinyStruct{FBool: true}, want: "{\n  \"f_bool\": true\n}\n"},
	}

	for _, tc := range testCases {
		tc := tc

		t.Run(tc.name, func(t *testing.T) {
			buf := &bytes.Buffer{}
			enc := jsoncolor.NewEncoder(buf)
			enc.SetEscapeHTML(false)
			enc.SetSortMapKeys(tc.sortMap)
			if tc.pretty {
				enc.SetIndent("", "  ")
			}
			if tc.color {
				clrs := jsoncolor.DefaultPalette()
				enc.SetPalette(clrs)
			}

			require.NoError(t, enc.Encode(tc.v))
			require.True(t, stdjson.Valid(buf.Bytes()))
			require.Equal(t, tc.want, buf.String())
		})
	}
}

func TestEncode_Slice(t *testing.T) {
	testCases := []struct {
		name   string
		pretty bool
		color  bool
		v      []interface{}
		want   string
	}{
		{name: "nil", pretty: true, v: nil, want: "null\n"},
		{name: "empty", pretty: true, v: []interface{}{}, want: "[]\n"},
		{name: "one", pretty: true, v: []interface{}{1}, want: "[\n  1\n]\n"},
		{name: "two", pretty: true, v: []interface{}{1, true}, want: "[\n  1,\n  true\n]\n"},
		{name: "three", pretty: true, v: []interface{}{1, true, "hello"}, want: "[\n  1,\n  true,\n  \"hello\"\n]\n"},
	}

	for _, tc := range testCases {
		tc := tc

		t.Run(tc.name, func(t *testing.T) {
			buf := &bytes.Buffer{}
			enc := jsoncolor.NewEncoder(buf)
			enc.SetEscapeHTML(false)
			if tc.pretty {
				enc.SetIndent("", "  ")
			}
			if tc.color {
				enc.SetPalette(jsoncolor.DefaultPalette())
			}

			require.NoError(t, enc.Encode(tc.v))
			require.True(t, stdjson.Valid(buf.Bytes()))
			require.Equal(t, tc.want, buf.String())
		})
	}
}

func TestEncode_SmallStruct(t *testing.T) {
	v := SmallStruct{
		FInt:   7,
		FSlice: []interface{}{64, true},
		FMap: map[string]interface{}{
			"m_float64": 64.64,
			"m_string":  "hello",
		},
		FTinyStruct: TinyStruct{FBool: true},
		FString:     "hello",
	}

	testCases := []struct {
		pretty bool
		color  bool
		want   string
	}{
		{pretty: false, color: false, want: "{\"f_int\":7,\"f_slice\":[64,true],\"f_map\":{\"m_float64\":64.64,\"m_string\":\"hello\"},\"f_tinystruct\":{\"f_bool\":true},\"f_string\":\"hello\"}\n"},
		{pretty: true, color: false, want: "{\n  \"f_int\": 7,\n  \"f_slice\": [\n    64,\n    true\n  ],\n  \"f_map\": {\n    \"m_float64\": 64.64,\n    \"m_string\": \"hello\"\n  },\n  \"f_tinystruct\": {\n    \"f_bool\": true\n  },\n  \"f_string\": \"hello\"\n}\n"},
	}

	for _, tc := range testCases {
		tc := tc

		t.Run(fmt.Sprintf("pretty_%v__color_%v", tc.pretty, tc.color), func(t *testing.T) {
			buf := &bytes.Buffer{}
			enc := jsoncolor.NewEncoder(buf)
			enc.SetEscapeHTML(false)
			enc.SetSortMapKeys(true)

			if tc.pretty {
				enc.SetIndent("", "  ")
			}
			if tc.color {
				enc.SetPalette(jsoncolor.DefaultPalette())
			}

			require.NoError(t, enc.Encode(v))
			require.True(t, stdjson.Valid(buf.Bytes()))
			require.Equal(t, tc.want, buf.String())
		})
	}
}

func TestEncode_Map_Nested(t *testing.T) {
	v := map[string]interface{}{
		"m_bool1": true,
		"m_nest1": map[string]interface{}{
			"m_nest1_bool": true,
			"m_nest2": map[string]interface{}{
				"m_nest2_bool": true,
				"m_nest3": map[string]interface{}{
					"m_nest3_bool": true,
				},
			},
		},
		"m_string1": "hello",
	}

	testCases := []struct {
		pretty bool
		color  bool
		want   string
	}{
		{pretty: false, want: "{\"m_bool1\":true,\"m_nest1\":{\"m_nest1_bool\":true,\"m_nest2\":{\"m_nest2_bool\":true,\"m_nest3\":{\"m_nest3_bool\":true}}},\"m_string1\":\"hello\"}\n"},
		{pretty: true, want: "{\n  \"m_bool1\": true,\n  \"m_nest1\": {\n    \"m_nest1_bool\": true,\n    \"m_nest2\": {\n      \"m_nest2_bool\": true,\n      \"m_nest3\": {\n        \"m_nest3_bool\": true\n      }\n    }\n  },\n  \"m_string1\": \"hello\"\n}\n"},
	}

	for _, tc := range testCases {
		tc := tc

		t.Run(fmt.Sprintf("pretty_%v__color_%v", tc.pretty, tc.color), func(t *testing.T) {
			buf := &bytes.Buffer{}
			enc := jsoncolor.NewEncoder(buf)
			enc.SetEscapeHTML(false)
			enc.SetSortMapKeys(true)
			if tc.pretty {
				enc.SetIndent("", "  ")
			}
			if tc.color {
				enc.SetPalette(jsoncolor.DefaultPalette())
			}

			require.NoError(t, enc.Encode(v))
			require.True(t, stdjson.Valid(buf.Bytes()))
			require.Equal(t, tc.want, buf.String())
		})
	}
}

// TestEncode_Map_StringNotInterface tests maps with a string key
// but the value type is not interface{}.
// For example, map[string]bool. This test is necessary because the
// encoder has a fast path for map[string]interface{}
func TestEncode_Map_StringNotInterface(t *testing.T) {
	testCases := []struct {
		pretty  bool
		color   bool
		sortMap bool
		v       map[string]bool
		want    string
	}{
		{pretty: false, sortMap: true, v: map[string]bool{}, want: "{}\n"},
		{pretty: false, sortMap: false, v: map[string]bool{}, want: "{}\n"},
		{pretty: true, sortMap: true, v: map[string]bool{}, want: "{}\n"},
		{pretty: true, sortMap: false, v: map[string]bool{}, want: "{}\n"},
		{pretty: false, sortMap: true, v: map[string]bool{"one": true}, want: "{\"one\":true}\n"},
		{pretty: false, sortMap: false, v: map[string]bool{"one": true}, want: "{\"one\":true}\n"},
		{pretty: false, sortMap: true, v: map[string]bool{"one": true, "two": false}, want: "{\"one\":true,\"two\":false}\n"},
		{pretty: true, sortMap: true, v: map[string]bool{"one": true, "two": false}, want: "{\n  \"one\": true,\n  \"two\": false\n}\n"},
	}

	for _, tc := range testCases {
		tc := tc

		t.Run(fmt.Sprintf("size_%d__pretty_%v__color_%v", len(tc.v), tc.pretty, tc.color), func(t *testing.T) {
			buf := &bytes.Buffer{}
			enc := jsoncolor.NewEncoder(buf)
			enc.SetEscapeHTML(false)
			enc.SetSortMapKeys(tc.sortMap)
			if tc.pretty {
				enc.SetIndent("", "  ")
			}
			if tc.color {
				enc.SetPalette(jsoncolor.DefaultPalette())
			}

			require.NoError(t, enc.Encode(tc.v))
			require.True(t, stdjson.Valid(buf.Bytes()))
			require.Equal(t, tc.want, buf.String())
		})
	}
}

func TestEncode_RawMessage(t *testing.T) {
	type RawStruct struct {
		FString string               `json:"f_string"`
		FRaw    jsoncolor.RawMessage `json:"f_raw"`
	}

	raw := jsoncolor.RawMessage(`{"one":1,"two":2}`)

	testCases := []struct {
		name   string
		pretty bool
		color  bool
		v      interface{}
		want   string
	}{
		{name: "empty", pretty: false, v: jsoncolor.RawMessage(`{}`), want: "{}\n"},
		{name: "no_pretty", pretty: false, v: raw, want: "{\"one\":1,\"two\":2}\n"},
		{name: "pretty", pretty: true, v: raw, want: "{\n  \"one\": 1,\n  \"two\": 2\n}\n"},
		{name: "pretty_struct", pretty: true, v: RawStruct{FString: "hello", FRaw: raw}, want: "{\n  \"f_string\": \"hello\",\n  \"f_raw\": {\n    \"one\": 1,\n    \"two\": 2\n  }\n}\n"},
	}

	for _, tc := range testCases {
		tc := tc

		t.Run(tc.name, func(t *testing.T) {
			buf := &bytes.Buffer{}
			enc := jsoncolor.NewEncoder(buf)
			enc.SetEscapeHTML(false)
			enc.SetSortMapKeys(true)
			if tc.pretty {
				enc.SetIndent("", "  ")
			}
			if tc.color {
				enc.SetPalette(jsoncolor.DefaultPalette())
			}

			err := enc.Encode(tc.v)
			require.NoError(t, err)
			require.True(t, stdjson.Valid(buf.Bytes()))
			require.Equal(t, tc.want, buf.String())
		})
	}
}

// TestEncode_Map_StringNotInterface tests map[string]json.RawMessage.
// This test is necessary because the encoder has a fast path
// for map[string]interface{}.
func TestEncode_Map_StringRawMessage(t *testing.T) {
	raw := jsoncolor.RawMessage(`{"one":1,"two":2}`)

	testCases := []struct {
		pretty  bool
		color   bool
		sortMap bool
		v       map[string]jsoncolor.RawMessage
		want    string
	}{
		{pretty: false, sortMap: true, v: map[string]jsoncolor.RawMessage{}, want: "{}\n"},
		{pretty: false, sortMap: false, v: map[string]jsoncolor.RawMessage{}, want: "{}\n"},
		{pretty: true, sortMap: true, v: map[string]jsoncolor.RawMessage{}, want: "{}\n"},
		{pretty: true, sortMap: false, v: map[string]jsoncolor.RawMessage{}, want: "{}\n"},
		{pretty: false, sortMap: true, v: map[string]jsoncolor.RawMessage{"msg1": raw, "msg2": raw}, want: "{\"msg1\":{\"one\":1,\"two\":2},\"msg2\":{\"one\":1,\"two\":2}}\n"},
		{pretty: true, sortMap: true, v: map[string]jsoncolor.RawMessage{"msg1": raw, "msg2": raw}, want: "{\n  \"msg1\": {\n    \"one\": 1,\n    \"two\": 2\n  },\n  \"msg2\": {\n    \"one\": 1,\n    \"two\": 2\n  }\n}\n"},
		{pretty: true, sortMap: false, v: map[string]jsoncolor.RawMessage{"msg1": raw}, want: "{\n  \"msg1\": {\n    \"one\": 1,\n    \"two\": 2\n  }\n}\n"},
	}

	for _, tc := range testCases {
		tc := tc

		name := fmt.Sprintf("size_%d__pretty_%v__color_%v__sort_%v", len(tc.v), tc.pretty, tc.color, tc.sortMap)
		t.Run(name, func(t *testing.T) {
			buf := &bytes.Buffer{}
			enc := jsoncolor.NewEncoder(buf)
			enc.SetEscapeHTML(false)
			enc.SetSortMapKeys(tc.sortMap)
			if tc.pretty {
				enc.SetIndent("", "  ")
			}
			if tc.color {
				enc.SetPalette(jsoncolor.DefaultPalette())
			}

			require.NoError(t, enc.Encode(tc.v))
			require.True(t, stdjson.Valid(buf.Bytes()))
			require.Equal(t, tc.want, buf.String())
		})
	}
}

func TestEncode_BigStruct(t *testing.T) {
	v := newBigStruct()

	testCases := []struct {
		pretty bool
		color  bool
		want   string
	}{
		{pretty: false, want: "{\"f_int\":-7,\"f_int8\":-8,\"f_int16\":-16,\"f_int32\":-32,\"f_int64\":-64,\"f_uint\":7,\"f_uint8\":8,\"f_uint16\":16,\"f_uint32\":32,\"f_uint64\":64,\"f_float32\":32.32,\"f_float64\":64.64,\"f_bool\":true,\"f_bytes\":\"aGVsbG8=\",\"f_nil\":null,\"f_string\":\"hello\",\"f_map\":{\"m_bool\":true,\"m_int64\":64,\"m_nil\":null,\"m_smallstruct\":{\"f_int\":7,\"f_slice\":[64,true],\"f_map\":{\"m_float64\":64.64,\"m_string\":\"hello\"},\"f_tinystruct\":{\"f_bool\":true},\"f_string\":\"hello\"},\"m_string\":\"hello\"},\"f_smallstruct\":{\"f_int\":7,\"f_slice\":[64,true],\"f_map\":{\"m_float64\":64.64,\"m_string\":\"hello\"},\"f_tinystruct\":{\"f_bool\":true},\"f_string\":\"hello\"},\"f_interface\":\"hello\",\"f_interfaces\":[64,\"hello\",true]}\n"},
		{pretty: true, want: "{\n  \"f_int\": -7,\n  \"f_int8\": -8,\n  \"f_int16\": -16,\n  \"f_int32\": -32,\n  \"f_int64\": -64,\n  \"f_uint\": 7,\n  \"f_uint8\": 8,\n  \"f_uint16\": 16,\n  \"f_uint32\": 32,\n  \"f_uint64\": 64,\n  \"f_float32\": 32.32,\n  \"f_float64\": 64.64,\n  \"f_bool\": true,\n  \"f_bytes\": \"aGVsbG8=\",\n  \"f_nil\": null,\n  \"f_string\": \"hello\",\n  \"f_map\": {\n    \"m_bool\": true,\n    \"m_int64\": 64,\n    \"m_nil\": null,\n    \"m_smallstruct\": {\n      \"f_int\": 7,\n      \"f_slice\": [\n        64,\n        true\n      ],\n      \"f_map\": {\n        \"m_float64\": 64.64,\n        \"m_string\": \"hello\"\n      },\n      \"f_tinystruct\": {\n        \"f_bool\": true\n      },\n      \"f_string\": \"hello\"\n    },\n    \"m_string\": \"hello\"\n  },\n  \"f_smallstruct\": {\n    \"f_int\": 7,\n    \"f_slice\": [\n      64,\n      true\n    ],\n    \"f_map\": {\n      \"m_float64\": 64.64,\n      \"m_string\": \"hello\"\n    },\n    \"f_tinystruct\": {\n      \"f_bool\": true\n    },\n    \"f_string\": \"hello\"\n  },\n  \"f_interface\": \"hello\",\n  \"f_interfaces\": [\n    64,\n    \"hello\",\n    true\n  ]\n}\n"},
	}

	for _, tc := range testCases {
		tc := tc

		t.Run(fmt.Sprintf("pretty_%v__color_%v", tc.pretty, tc.color), func(t *testing.T) {
			buf := &bytes.Buffer{}
			enc := jsoncolor.NewEncoder(buf)
			enc.SetEscapeHTML(false)
			enc.SetSortMapKeys(true)
			if tc.pretty {
				enc.SetIndent("", "  ")
			}
			if tc.color {
				enc.SetPalette(jsoncolor.DefaultPalette())
			}

			require.NoError(t, enc.Encode(v))
			require.True(t, stdjson.Valid(buf.Bytes()))
			require.Equal(t, tc.want, buf.String())
		})
	}
}

// TestEncode_Map_Not_StringInterface tests map encoding where
// the map is not map[string]interface{} (for which the encoder
// has a fast path).
//
// NOTE: Currently the encoder is broken wrt colors enabled
// for non-string map keys, though that is kinda JSON-illegal anyway.
func TestEncode_Map_Not_StringInterface(t *testing.T) {
	buf := &bytes.Buffer{}
	enc := jsoncolor.NewEncoder(buf)
	enc.SetEscapeHTML(false)
	enc.SetSortMapKeys(true)
	enc.SetPalette(jsoncolor.DefaultPalette())
	enc.SetIndent("", "  ")

	v := map[int32]string{
		0: "zero",
		1: "one",
		2: "two",
	}

	require.NoError(t, enc.Encode(v))
	require.False(t, stdjson.Valid(buf.Bytes()),
		"expected to be invalid JSON because the encoder currently doesn't handle maps with non-string keys")
}

// BigStruct is a big test struct.
type BigStruct struct {
	FInt         int                    `json:"f_int"`
	FInt8        int8                   `json:"f_int8"`
	FInt16       int16                  `json:"f_int16"`
	FInt32       int32                  `json:"f_int32"`
	FInt64       int64                  `json:"f_int64"`
	FUint        uint                   `json:"f_uint"`
	FUint8       uint8                  `json:"f_uint8"`
	FUint16      uint16                 `json:"f_uint16"`
	FUint32      uint32                 `json:"f_uint32"`
	FUint64      uint64                 `json:"f_uint64"`
	FFloat32     float32                `json:"f_float32"`
	FFloat64     float64                `json:"f_float64"`
	FBool        bool                   `json:"f_bool"`
	FBytes       []byte                 `json:"f_bytes"`
	FNil         interface{}            `json:"f_nil"`
	FString      string                 `json:"f_string"`
	FMap         map[string]interface{} `json:"f_map"`
	FSmallStruct SmallStruct            `json:"f_smallstruct"`
	FInterface   interface{}            `json:"f_interface"`
	FInterfaces  []interface{}          `json:"f_interfaces"`
}

// SmallStruct is a small test struct.
type SmallStruct struct {
	FInt        int                    `json:"f_int"`
	FSlice      []interface{}          `json:"f_slice"`
	FMap        map[string]interface{} `json:"f_map"`
	FTinyStruct TinyStruct             `json:"f_tinystruct"`
	FString     string                 `json:"f_string"`
}

// Tiny Struct is a tiny test struct.
type TinyStruct struct {
	FBool bool `json:"f_bool"`
}

func newBigStruct() BigStruct {
	return BigStruct{
		FInt:     -7,
		FInt8:    -8,
		FInt16:   -16,
		FInt32:   -32,
		FInt64:   -64,
		FUint:    7,
		FUint8:   8,
		FUint16:  16,
		FUint32:  32,
		FUint64:  64,
		FFloat32: 32.32,
		FFloat64: 64.64,
		FBool:    true,
		FBytes:   []byte("hello"),
		FNil:     nil,
		FString:  "hello",
		FMap: map[string]interface{}{
			"m_int64":       int64(64),
			"m_string":      "hello",
			"m_bool":        true,
			"m_nil":         nil,
			"m_smallstruct": newSmallStruct(),
		},
		FSmallStruct: newSmallStruct(),
		FInterface:   interface{}("hello"),
		FInterfaces:  []interface{}{int64(64), "hello", true},
	}
}

func newSmallStruct() SmallStruct {
	return SmallStruct{
		FInt:   7,
		FSlice: []interface{}{64, true},
		FMap: map[string]interface{}{
			"m_float64": 64.64,
			"m_string":  "hello",
		},
		FTinyStruct: TinyStruct{FBool: true},
		FString:     "hello",
	}
}

func TestEquivalenceRecords(t *testing.T) {
	rec := makeRecords(t, 10000)[0]

	bufStdj := &bytes.Buffer{}
	err := stdjson.NewEncoder(bufStdj).Encode(rec)
	require.NoError(t, err)

	bufSegmentj := &bytes.Buffer{}
	err = json.NewEncoder(bufSegmentj).Encode(rec)
	require.NoError(t, err)
	require.NotEqual(t, bufStdj.String(), bufSegmentj.String(), "segmentj encodes time.Duration to string; stdlib does not")

	bufJ := &bytes.Buffer{}
	err = jsoncolor.NewEncoder(bufJ).Encode(rec)
	require.Equal(t, bufStdj.String(), bufJ.String())
}

// TextMarshaler implements encoding.TextMarshaler
type TextMarshaler struct {
	Text string
}

func (t TextMarshaler) MarshalText() ([]byte, error) {
	return []byte(t.Text), nil
}

func TestEncode_TextMarshaler(t *testing.T) {
	buf := &bytes.Buffer{}
	enc := jsoncolor.NewEncoder(buf)
	enc.SetPalette(&jsoncolor.Palette{
		TextMarshaler: colors.Raw("\x1b[36m", colors.Reset),
	})

	text := TextMarshaler{Text: "example text"}

	require.NoError(t, enc.Encode(text))
	require.Equal(t, "\x1b[36m\"example text\"\x1b[0m\n", buf.String(),
		"expected TextMarshaler encoding to use Palette.TextMarshaler")
}

// TestEncode_TextMarshaler_FallbackToString verifies that when
// Palette.TextMarshaler is unset (the zero value), values implementing
// encoding.TextMarshaler are colored with Palette.String, and that an
// explicitly set Palette.TextMarshaler takes precedence over Palette.String.
// See issue #53.
func TestEncode_TextMarshaler_FallbackToString(t *testing.T) {
	const (
		str   = "\x1b[32m" // green (String)
		tmClr = "\x1b[36m" // cyan (TextMarshaler)
		reset = "\x1b[0m"
	)

	testCases := []struct {
		name string
		clrs *jsoncolor.Palette
		want string
	}{
		{
			name: "unset TextMarshaler falls back to String",
			clrs: &jsoncolor.Palette{String: colors.Raw(str, colors.Reset)},
			want: str + `"example text"` + reset + "\n",
		},
		{
			name: "explicit TextMarshaler overrides String",
			clrs: &jsoncolor.Palette{
				String:        colors.Raw(str, colors.Reset),
				TextMarshaler: colors.Raw(tmClr, colors.Reset),
			},
			want: tmClr + `"example text"` + reset + "\n",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			buf := &bytes.Buffer{}
			enc := jsoncolor.NewEncoder(buf)
			enc.SetPalette(tc.clrs)

			require.NoError(t, enc.Encode(TextMarshaler{Text: "example text"}))
			require.Equal(t, tc.want, buf.String())
		})
	}
}

// puncEncode encodes v with the given Palette and returns the output, using
// no-HTML-escaping and sorted map keys so output is deterministic.
func puncEncode(t *testing.T, clrs *jsoncolor.Palette, v interface{}) string {
	t.Helper()
	buf := &bytes.Buffer{}
	enc := jsoncolor.NewEncoder(buf)
	enc.SetEscapeHTML(false)
	enc.SetSortMapKeys(true)
	enc.SetIndent("", "  ")
	enc.SetPalette(clrs)
	require.NoError(t, enc.Encode(v))
	return buf.String()
}

// TestEncode_Punc_OnlyPunc verifies the backward-compatible behavior: when only
// Palette.Punc is set, all punctuation ([ ] { } , :) is colored with Punc.
func TestEncode_Punc_OnlyPunc(t *testing.T) {
	const punc = "\x1b[1m" // bold
	clrs := &jsoncolor.Palette{Punc: colors.Raw(punc, colors.Reset)}

	// Object inside an array exercises [ ] { } , and : .
	v := []interface{}{
		map[string]interface{}{"a": 1, "b": 2},
		3,
	}

	got := puncEncode(t, clrs, v)

	const reset = "\x1b[0m"
	// Keys and scalar values have no color set, so they render bare: an
	// empty Color emits neither a prefix nor a reset.
	key := func(s string) string { return "\"" + s + "\"" }
	val := func(s string) string { return s }
	// Every structural punctuation char is wrapped with the Punc color.
	want := punc + "[" + reset + "\n  " +
		punc + "{" + reset + "\n    " +
		key("a") + punc + ":" + reset + " " + val("1") + punc + "," + reset + "\n    " +
		key("b") + punc + ":" + reset + " " + val("2") + "\n  " +
		punc + "}" + reset + punc + "," + reset + "\n  " +
		val("3") + "\n" +
		punc + "]" + reset + "\n"

	require.Equal(t, want, got,
		"setting only Punc should color all punctuation identically")
}

// TestEncode_Punc_GranularOverride verifies that a granular field overrides only
// its punctuation class, while the remaining classes fall back to Punc.
func TestEncode_Punc_GranularOverride(t *testing.T) {
	const (
		punc     = "\x1b[1m"  // bold (fallback)
		brackets = "\x1b[31m" // red (override for [ ])
		reset    = "\x1b[0m"
	)
	clrs := &jsoncolor.Palette{
		Punc:     colors.Raw(punc, colors.Reset),
		Brackets: colors.Raw(brackets, colors.Reset),
	}

	v := []interface{}{
		map[string]interface{}{"a": 1},
	}

	got := puncEncode(t, clrs, v)

	key := func(s string) string { return "\"" + s + "\"" }
	val := func(s string) string { return s }
	// Brackets use the granular color; braces, comma and colon fall back to Punc.
	want := brackets + "[" + reset + "\n  " +
		punc + "{" + reset + "\n    " +
		key("a") + punc + ":" + reset + " " + val("1") + "\n  " +
		punc + "}" + reset + "\n" +
		brackets + "]" + reset + "\n"

	require.Equal(t, want, got,
		"Brackets should override only [ and ]; other punctuation falls back to Punc")
}

// TestEncode_Punc_AllGranular verifies that each granular field governs exactly
// its own punctuation class when all of them are set.
func TestEncode_Punc_AllGranular(t *testing.T) {
	const (
		brackets = "\x1b[31m" // [ ]
		braces   = "\x1b[32m" // { }
		comma    = "\x1b[33m" // ,
		colon    = "\x1b[34m" // :
		reset    = "\x1b[0m"
	)
	clrs := &jsoncolor.Palette{
		// Punc deliberately unset; every class has its own color.
		Brackets: colors.Raw(brackets, colors.Reset),
		Braces:   colors.Raw(braces, colors.Reset),
		Comma:    colors.Raw(comma, colors.Reset),
		Colon:    colors.Raw(colon, colors.Reset),
	}

	v := []interface{}{
		map[string]interface{}{"a": 1, "b": 2},
	}

	got := puncEncode(t, clrs, v)

	key := func(s string) string { return "\"" + s + "\"" }
	val := func(s string) string { return s }
	want := brackets + "[" + reset + "\n  " +
		braces + "{" + reset + "\n    " +
		key("a") + colon + ":" + reset + " " + val("1") + comma + "," + reset + "\n    " +
		key("b") + colon + ":" + reset + " " + val("2") + "\n  " +
		braces + "}" + reset + "\n" +
		brackets + "]" + reset + "\n"

	require.Equal(t, want, got,
		"each granular punctuation field should govern exactly its own class")
}

// TestAppendIndenter verifies that an external caller can construct an
// Indenter via the exported NewIndenter constructor and pass it to the
// exported Append function. See issue #37.
func TestAppendIndenter(t *testing.T) {
	m := map[string]interface{}{"a": 1}

	// A nil *Indenter produces compact output.
	var nilIndenter *jsoncolor.Indenter
	b, err := jsoncolor.Append(nil, m, jsoncolor.EscapeHTML|jsoncolor.SortMapKeys, nil, nilIndenter)
	require.NoError(t, err)
	require.Equal(t, `{"a":1}`, string(b))

	// An Indenter constructed via NewIndenter indents the output, matching
	// the behavior of encoding/json.MarshalIndent.
	indentr := jsoncolor.NewIndenter("", "  ")
	b, err = jsoncolor.Append(nil, m, jsoncolor.EscapeHTML|jsoncolor.SortMapKeys, nil, indentr)
	require.NoError(t, err)

	want, err := stdjson.MarshalIndent(m, "", "  ")
	require.NoError(t, err)
	require.Equal(t, string(want), string(b))

	// NewIndenter with empty prefix and indent is equivalent to a nil
	// Indenter, producing compact output.
	disabled := jsoncolor.NewIndenter("", "")
	b, err = jsoncolor.Append(nil, m, jsoncolor.EscapeHTML|jsoncolor.SortMapKeys, nil, disabled)
	require.NoError(t, err)
	require.Equal(t, `{"a":1}`, string(b))
}

// nilEmbedInner is embedded by pointer in the structs below. When the pointer
// is nil, the encoder must omit the promoted field cleanly.
type nilEmbedInner struct {
	X int
}

type nilEmbedOnly struct {
	*nilEmbedInner
}

type nilEmbedFirst struct {
	*nilEmbedInner
	A int
	C int
}

type nilEmbedMiddle struct {
	A int
	*nilEmbedInner
	C int
}

type nilEmbedLast struct {
	A int
	C int
	*nilEmbedInner
}

type nilEmbedL1 struct {
	*nilEmbedInner
}

// nilEmbedChain promotes X through two levels of embedded pointers, so the
// nil can sit at either level.
type nilEmbedChain struct {
	A int
	*nilEmbedL1
	C int
}

// nilEmbedValueOuter embeds nilEmbedL1 by value, so X is promoted through a
// value embed and then a pointer embed.
type nilEmbedValueOuter struct {
	A int
	nilEmbedL1
	C int
}

// ansiRe matches ANSI SGR escape sequences.
var ansiRe = regexp.MustCompile("\x1b\\[[0-9;]*m")

// TestEncode_NilEmbeddedStructPointer verifies that a nil embedded struct
// pointer does not leave a dangling separator or newline behind when its
// promoted field is omitted, regardless of position, colorization or
// indentation. Output (with ANSI stripped) must match encoding/json exactly.
// See issue #56.
func TestEncode_NilEmbeddedStructPointer(t *testing.T) {
	values := []interface{}{
		nilEmbedOnly{},
		nilEmbedFirst{A: 1, C: 2},
		nilEmbedMiddle{A: 1, C: 2},
		nilEmbedLast{A: 1, C: 2},
		nilEmbedChain{A: 1, C: 2},
		nilEmbedChain{A: 1, nilEmbedL1: &nilEmbedL1{}, C: 2},
		nilEmbedChain{A: 1, nilEmbedL1: &nilEmbedL1{nilEmbedInner: &nilEmbedInner{X: 3}}, C: 2},
		nilEmbedValueOuter{A: 1, C: 2},
		nilEmbedValueOuter{A: 1, nilEmbedL1: nilEmbedL1{nilEmbedInner: &nilEmbedInner{X: 3}}, C: 2},
	}

	palettes := []struct {
		name string
		clrs *jsoncolor.Palette
	}{
		{name: "nocolor", clrs: nil},
		{name: "color", clrs: jsoncolor.DefaultPalette()},
	}

	for i, v := range values {
		for _, pal := range palettes {
			for _, indent := range []bool{false, true} {
				name := fmt.Sprintf("%d_%T/%s/indent=%v", i, v, pal.name, indent)
				t.Run(name, func(t *testing.T) {
					var want []byte
					var err error
					if indent {
						want, err = stdjson.MarshalIndent(v, "", "  ")
					} else {
						want, err = stdjson.Marshal(v)
					}
					require.NoError(t, err)

					buf := &bytes.Buffer{}
					enc := jsoncolor.NewEncoder(buf)
					enc.SetPalette(pal.clrs)
					if indent {
						enc.SetIndent("", "  ")
					}
					require.NoError(t, enc.Encode(v))

					got := ansiRe.ReplaceAll(buf.Bytes(), nil)
					require.Equal(t, string(want)+"\n", string(got))
				})
			}
		}
	}
}

// The types below exercise omitempty on fields promoted through an embedded
// struct pointer. See issue #59.

type omitEmbedInner struct {
	X int    `json:",omitempty"`
	Y string `json:",omitempty"`
}

type omitEmbedMiddle struct {
	A int
	*omitEmbedInner
	C int
}

type omitEmbedSliceInner struct {
	S []int `json:",omitempty"`
}

// omitEmbedSliceLast places the embedded pointer as the last field, so an
// emptiness check that reads the pointer word as a slice header would read
// past the end of the struct.
type omitEmbedSliceLast struct {
	A int
	*omitEmbedSliceInner
}

type omitEmbedL2 struct {
	Z int `json:",omitempty"`
}

type omitEmbedL1 struct {
	*omitEmbedL2
}

// omitEmbedChain promotes Z through two levels of embedded pointers.
type omitEmbedChain struct {
	A int
	*omitEmbedL1
	C int
}

// TestEncode_OmitEmptyThroughEmbeddedPointer verifies that omitempty on a
// field promoted through one or more embedded struct pointers is evaluated
// against the promoted field itself, not against the pointer word in the
// outer struct, and that output matches encoding/json exactly.
func TestEncode_OmitEmptyThroughEmbeddedPointer(t *testing.T) {
	values := []interface{}{
		omitEmbedMiddle{A: 1, omitEmbedInner: &omitEmbedInner{}, C: 2},
		omitEmbedMiddle{A: 1, omitEmbedInner: &omitEmbedInner{X: 5, Y: "y"}, C: 2},
		omitEmbedMiddle{A: 1, C: 2},
		omitEmbedSliceLast{A: 1, omitEmbedSliceInner: &omitEmbedSliceInner{}},
		omitEmbedSliceLast{A: 1, omitEmbedSliceInner: &omitEmbedSliceInner{S: []int{7}}},
		omitEmbedChain{A: 1, omitEmbedL1: &omitEmbedL1{omitEmbedL2: &omitEmbedL2{}}, C: 2},
		omitEmbedChain{A: 1, omitEmbedL1: &omitEmbedL1{omitEmbedL2: &omitEmbedL2{Z: 9}}, C: 2},
		omitEmbedChain{A: 1, omitEmbedL1: &omitEmbedL1{}, C: 2},
	}

	for i, v := range values {
		t.Run(fmt.Sprintf("%d_%T", i, v), func(t *testing.T) {
			want, err := stdjson.Marshal(v)
			require.NoError(t, err)

			got, err := jsoncolor.Marshal(v)
			require.NoError(t, err)
			require.Equal(t, string(want), string(got))
		})
	}
}

// indentLeakMarshaler implements json.Marshaler, returning an object so that
// the encoder re-enters its indenting logic for the nested value.
type indentLeakMarshaler struct{}

func (indentLeakMarshaler) MarshalJSON() ([]byte, error) {
	return []byte(`{"k":[1,2]}`), nil
}

// TestEncode_IndentDepthAfterFailedEncode verifies that an Encode that fails
// partway through a struct, array or map does not leave the Encoder's
// indenter at a stale depth, so that the next Encode on the same Encoder is
// indented exactly as encoding/json would. It also verifies that a nested
// json.Marshaler value, which re-enters the encoder mid-encode, still indents
// correctly after a prior failure. See issue #58.
func TestEncode_IndentDepthAfterFailedEncode(t *testing.T) {
	type inner struct{ F func() }
	type outer struct{ Bad inner }
	type withMarshaler struct {
		A int
		M indentLeakMarshaler
	}

	failing := []interface{}{
		outer{},                      // fails two struct levels deep
		[]func(){nil},                // fails inside an array
		map[string]func(){"a": nil},  // fails inside a map
		[]interface{}{[]func(){nil}}, // fails inside a nested array
	}

	followUps := []interface{}{
		map[string]int{"a": 1},
		[]int{1, 2},
		withMarshaler{A: 1},
	}

	for _, bad := range failing {
		for _, good := range followUps {
			name := fmt.Sprintf("%T_then_%T", bad, good)
			t.Run(name, func(t *testing.T) {
				wantBuf := &bytes.Buffer{}
				stdEnc := stdjson.NewEncoder(wantBuf)
				stdEnc.SetIndent("", "  ")
				require.NoError(t, stdEnc.Encode(good))

				buf := &bytes.Buffer{}
				enc := jsoncolor.NewEncoder(buf)
				enc.SetIndent("", "  ")
				require.Error(t, enc.Encode(bad))

				buf.Reset()
				require.NoError(t, enc.Encode(good))
				require.Equal(t, wantBuf.String(), buf.String())
			})
		}
	}
}

// TestEncode_MapStringRawMessage_InvalidValue verifies that an invalid
// RawMessage value in a map[string]RawMessage produces an error regardless of
// whether map keys are sorted or output is indented, and that a valid map
// still encodes correctly on both paths. See issue #62.
func TestEncode_MapStringRawMessage_InvalidValue(t *testing.T) {
	invalid := map[string]jsoncolor.RawMessage{
		"a": jsoncolor.RawMessage(`{"x":1}`),
		"b": jsoncolor.RawMessage(`{bad`),
	}
	valid := map[string]jsoncolor.RawMessage{
		"a": jsoncolor.RawMessage(`{"x":1}`),
		"b": jsoncolor.RawMessage(`[1,2]`),
	}

	for _, sorted := range []bool{false, true} {
		for _, indent := range []bool{false, true} {
			name := fmt.Sprintf("sorted=%v/indent=%v", sorted, indent)
			t.Run(name, func(t *testing.T) {
				newEnc := func(buf *bytes.Buffer) *jsoncolor.Encoder {
					enc := jsoncolor.NewEncoder(buf)
					enc.SetSortMapKeys(sorted)
					if indent {
						enc.SetIndent("", "  ")
					}
					return enc
				}

				buf := &bytes.Buffer{}
				require.Error(t, newEnc(buf).Encode(invalid))
				require.Empty(t, buf.String(), "nothing should be written on error")

				buf.Reset()
				require.NoError(t, newEnc(buf).Encode(valid))
				require.True(t, stdjson.Valid(buf.Bytes()), "invalid JSON: %q", buf.String())

				// Semantic comparison with encoding/json, since the unsorted
				// path may emit keys in any order.
				var got, want interface{}
				require.NoError(t, stdjson.Unmarshal(buf.Bytes(), &got))
				wantBytes, err := stdjson.Marshal(valid)
				require.NoError(t, err)
				require.NoError(t, stdjson.Unmarshal(wantBytes, &want))
				require.Equal(t, want, got)
			})
		}
	}
}

// emptyColorValue exercises every token type the colored walk emits: null,
// bool, number, string, key, bytes, time, TextMarshaler, RawMessage and all
// four punctuation classes.
var emptyColorValue = map[string]interface{}{
	"null":   nil,
	"bool":   true,
	"int":    42,
	"float":  1.5,
	"str":    "s",
	"bytes":  []byte("b"),
	"time":   time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC),
	"tm":     TextMarshaler{Text: "t"},
	"raw":    jsoncolor.RawMessage(`{"k":[1,"v",null]}`),
	"nested": []interface{}{1, "x", map[string]interface{}{"y": false}},
}

func encodeWith(t *testing.T, clrs *jsoncolor.Palette, indent bool, v interface{}) string {
	t.Helper()
	buf := &bytes.Buffer{}
	enc := jsoncolor.NewEncoder(buf)
	enc.SetSortMapKeys(true)
	enc.SetPalette(clrs)
	if indent {
		enc.SetIndent("", "  ")
	}
	require.NoError(t, enc.Encode(v))
	return buf.String()
}

// TestEncode_EmptyColors_NoReset verifies the documented contract that an
// empty Color results in no colorization: a non-nil but empty palette must
// produce output byte-identical to a nil palette, with no stray ANSI reset
// after any token. See issue #54.
func TestEncode_EmptyColors_NoReset(t *testing.T) {
	for _, indent := range []bool{false, true} {
		t.Run(fmt.Sprintf("indent=%v", indent), func(t *testing.T) {
			want := encodeWith(t, nil, indent, emptyColorValue)
			got := encodeWith(t, &jsoncolor.Palette{}, indent, emptyColorValue)
			require.Equal(t, want, got)
			require.NotContains(t, got, "\x1b[")
		})
	}
}

// TestEncode_PartialColors_OnlySetFieldsEmit verifies that a palette with a
// single field set colors exactly that token type and leaves every other
// token bare, with no reset anywhere else.
func TestEncode_PartialColors_OnlySetFieldsEmit(t *testing.T) {
	const (
		green = "\x1b[32m"
		reset = "\x1b[0m"
	)
	clrs := &jsoncolor.Palette{String: colors.Raw(green, colors.Reset)}
	got := encodeWith(t, clrs, false, emptyColorValue)

	// Strip the string coloring and the result must equal the plain output.
	plain := strings.ReplaceAll(strings.ReplaceAll(got, green, ""), reset, "")
	require.Equal(t, encodeWith(t, nil, false, emptyColorValue), plain)

	// Every reset must be preceded by a green-colored string token, so the
	// counts match and there are no bare resets.
	require.Equal(t, strings.Count(got, green), strings.Count(got, reset))
	require.Equal(t, 4, strings.Count(got, green), "str, tm (falls back to String), nested x, and v inside raw")
}

// TestEncode_DefaultPalette_NoPuncReset verifies that DefaultPalette, whose
// Punc is intentionally empty, emits no reset after punctuation.
func TestEncode_DefaultPalette_NoPuncReset(t *testing.T) {
	const reset = "\x1b[0m"
	got := encodeWith(t, jsoncolor.DefaultPalette(), false, map[string]interface{}{"a": 1, "b": []interface{}{true}})
	for _, punc := range []string{"{", "}", "[", "]", ",", ":"} {
		require.NotContains(t, got, punc+reset, "bare reset after %q in %q", punc, got)
	}
}

// rawMarshaler implements json.Marshaler with a caller-supplied payload, so
// malformed output can be pushed through the Marshaler re-encoding path.
type rawMarshaler struct{ raw string }

func (m rawMarshaler) MarshalJSON() ([]byte, error) { return []byte(m.raw), nil }

// TestEncode_TrustedMalformedRawMessage_NoDepthLeak verifies that a trusted
// RawMessage which is not well-formed JSON, emitted verbatim per the
// TrustRawMessage contract, does not leave the Encoder's indenter at a stale
// depth for the next Encode.
func TestEncode_TrustedMalformedRawMessage_NoDepthLeak(t *testing.T) {
	malformed := []interface{}{
		map[string]interface{}{"a": jsoncolor.RawMessage(`[1,2`), "b": 1},
		map[string]interface{}{"a": jsoncolor.RawMessage(`{"x":[1,@]}`)},
		jsoncolor.RawMessage(`{"k":{"n":[`),
		[]interface{}{rawMarshaler{raw: `[[1,`}},
	}

	wantBuf := &bytes.Buffer{}
	stdEnc := stdjson.NewEncoder(wantBuf)
	stdEnc.SetIndent("", "  ")
	require.NoError(t, stdEnc.Encode(map[string]int{"z": 1}))

	for i, bad := range malformed {
		t.Run(fmt.Sprintf("%d_%T", i, bad), func(t *testing.T) {
			buf := &bytes.Buffer{}
			enc := jsoncolor.NewEncoder(buf)
			enc.SetIndent("", "  ")
			enc.SetTrustRawMessage(true)
			require.NoError(t, enc.Encode(bad), "trusted messages are emitted without error")

			buf.Reset()
			require.NoError(t, enc.Encode(map[string]int{"z": 1}))
			require.Equal(t, wantBuf.String(), buf.String())
		})
	}
}

// TestEncode_TrustedMalformedRawMessage_Verbatim checks that trusted JSON with
// a comma or a closing bracket out of place is written as it is, without a
// panic, from a RawMessage and from MarshalJSON.
func TestEncode_TrustedMalformedRawMessage_Verbatim(t *testing.T) {
	for _, in := range []string{`,`, `{},1`, `1,2`, `[1],`, `}`, `]`, `{}}`, `[]]`, `[1}`, `{"a":1]`, `{"a":[1}}`} {
		for name, v := range map[string]any{"RawMessage": jsoncolor.RawMessage(in), "MarshalJSON": rawMarshaler{raw: in}} {
			for _, indent := range []string{"", "  "} {
				for _, clrs := range []*jsoncolor.Palette{nil, jsoncolor.DefaultPalette()} {
					t.Run(fmt.Sprintf("%s/%s/indent=%q/color=%v", in, name, indent, clrs != nil), func(t *testing.T) {
						buf := &bytes.Buffer{}
						enc := jsoncolor.NewEncoder(buf)
						enc.SetTrustRawMessage(true)
						enc.SetIndent("", indent)
						enc.SetPalette(clrs)
						require.NoError(t, enc.Encode(v))
						require.Equal(t, in+"\n", buf.String())
					})
				}
			}
		}
	}
}

// TestEncode_NilBytes_SingleColor verifies that a nil []byte is a single null
// token colored by Palette.Null alone, and a non-nil []byte a single bytes
// token colored by Palette.Bytes alone, with exactly one reset each.
func TestEncode_NilBytes_SingleColor(t *testing.T) {
	const reset = "\x1b[0m"
	clrs := &jsoncolor.Palette{Bytes: colors.Raw("B", colors.Reset), Null: colors.Raw("N", colors.Reset)}

	buf := &bytes.Buffer{}
	enc := jsoncolor.NewEncoder(buf)
	enc.SetPalette(clrs)

	require.NoError(t, enc.Encode(struct{ B []byte }{}))
	require.Equal(t, `{"B":Nnull`+reset+"}\n", buf.String())

	buf.Reset()
	require.NoError(t, enc.Encode(struct{ B []byte }{B: []byte("a")}))
	require.Equal(t, `{"B":B"YQ=="`+reset+"}\n", buf.String())
}

// TestEncode_RawMessageLineTerminators checks that U+2028 and U+2029 in a
// RawMessage's strings and keys are escaped also without HTML escaping, as
// Go 1.27's encoding/json does, with colors, and
// for a trusted RawMessage that isn't valid JSON.
func TestEncode_RawMessageLineTerminators(t *testing.T) {
	raw := jsoncolor.RawMessage("{\"k\u2029\": [\"a\u2028b\", 1]}")
	const want = `{"k\u2029":["a\u2028b",1]}`

	got, err := jsoncolor.Append(nil, raw, 0, nil, nil)
	require.NoError(t, err)
	require.Equal(t, want, string(got))

	var buf bytes.Buffer
	enc := jsoncolor.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	require.NoError(t, enc.Encode(raw))
	require.Equal(t, want+"\n", buf.String())

	got, err = jsoncolor.Append(nil, raw, 0, jsoncolor.DefaultPalette(), nil)
	require.NoError(t, err)
	require.NotContains(t, string(got), "\u2028")
	require.NotContains(t, string(got), "\u2029")
	require.Contains(t, string(got), `a\u2028b`)
	require.Contains(t, string(got), `k\u2029`)

	// A trusted RawMessage that isn't valid JSON is written as it is,
	// compact or indented, but for the escapes.
	bad := jsoncolor.RawMessage("{\"a\u2028\": ")
	got, err = jsoncolor.Append(nil, bad, jsoncolor.TrustRawMessage, nil, nil)
	require.NoError(t, err)
	require.Equal(t, `{"a\u2028": `, string(got))
	got, err = jsoncolor.Append(nil, bad, jsoncolor.TrustRawMessage, nil, jsoncolor.NewIndenter("", "  "))
	require.NoError(t, err)
	require.Equal(t, `{"a\u2028": `, string(got))
}

// TestEncode_TrustedInvalidLineTerminatorsHTML checks that U+2028 and
// U+2029 are escaped wherever they are in a trusted RawMessage that isn't
// valid JSON, also with EscapeHTML, whose escaping applies only in what
// look like strings: outside them, and after a backslash.
func TestEncode_TrustedInvalidLineTerminatorsHTML(t *testing.T) {
	for in, want := range map[string]string{
		"?\u2028<>&\u2029":    `?\u2028<>&\u2029`,
		"[\"<\u2028\",\u2029": `["\u003c\u2028",\u2029`,
		"[\"\\\u2028\"":       `["\\u2028"`,
	} {
		for _, ind := range []*jsoncolor.Indenter{nil, jsoncolor.NewIndenter("", "  ")} {
			got, err := jsoncolor.Append(nil, jsoncolor.RawMessage(in),
				jsoncolor.TrustRawMessage|jsoncolor.EscapeHTML, nil, ind)
			require.NoError(t, err, "%q", in)
			require.Equal(t, want, string(got), "%q", in)
		}
	}
}

// sharedJSON's MarshalJSON returns the bytes it holds, not a copy.
type sharedJSON struct{ b []byte }

func (s sharedJSON) MarshalJSON() ([]byte, error) { return s.b, nil }

// TestAppend_RawMessageInSpareCapacity checks that a RawMessage passed to
// Append in the spare capacity of the buffer it writes to, or a MarshalJSON
// method's output there, is read before it is overwritten, when the output is longer than the input: by escapes,
// colors or indentation.
func TestAppend_RawMessageInSpareCapacity(t *testing.T) {
	for _, in := range []string{
		"\"a\u2028b\"",
		"[\"a\u2028b\", 2, \"<&>\"]",
		`{"k": [1, {"x": "y"}], "z": null}`,
	} {
		for _, tc := range []struct {
			name  string
			flags jsoncolor.AppendFlags
			clrs  *jsoncolor.Palette
			ind   *jsoncolor.Indenter
		}{
			{"plain", 0, nil, nil},
			{"trusted", jsoncolor.TrustRawMessage, nil, nil},
			{"html", jsoncolor.EscapeHTML, nil, nil},
			{"colors", 0, jsoncolor.DefaultPalette(), nil},
			{"indent", 0, nil, jsoncolor.NewIndenter("", "  ")},
		} {
			want, err := jsoncolor.Append(nil, jsoncolor.RawMessage(in), tc.flags, tc.clrs, tc.ind)
			require.NoError(t, err)

			buf := append(make([]byte, 0, 4*len(in)), in...)
			got, err := jsoncolor.Append(buf[:0], jsoncolor.RawMessage(buf), tc.flags, tc.clrs, tc.ind)
			require.NoError(t, err, "%s %q", tc.name, in)
			require.Equal(t, string(want), string(got), "%s %q", tc.name, in)

			// So is the output of a MarshalJSON method.
			buf = append(make([]byte, 0, 4*len(in)), in...)
			got, err = jsoncolor.Append(buf[:0], sharedJSON{buf}, tc.flags, tc.clrs, tc.ind)
			require.NoError(t, err, "MarshalJSON %s %q", tc.name, in)
			require.Equal(t, string(want), string(got), "MarshalJSON %s %q", tc.name, in)

		}
	}
}

// TestParse_ZeroCopyRawMessageAppend: a RawMessage decoded with
// DontCopyRawMessage, as with ZeroCopy, points into the input, with a
// capacity of its length, so that appending to it doesn't write over the
// input after it, which Parse returns as the rest or decodes next (#156).
func TestParse_ZeroCopyRawMessageAppend(t *testing.T) {
	tests := []struct {
		name string
		doc  string
		// new returns a new value to decode into, and a function that
		// returns the RawMessage decoded into it.
		new func() (any, func() jsoncolor.RawMessage)
		// at is the offset of the RawMessage in the input.
		at int
	}{
		{"top", `1 2`, func() (any, func() jsoncolor.RawMessage) {
			var raw jsoncolor.RawMessage
			return &raw, func() jsoncolor.RawMessage { return raw }
		}, 0},
		{"field", `{"A":[1],"B":2}`, func() (any, func() jsoncolor.RawMessage) {
			var v struct {
				A jsoncolor.RawMessage
				B int
			}
			return &v, func() jsoncolor.RawMessage { return v.A }
		}, 5},
	}
	for _, f := range []struct {
		name  string
		flags jsoncolor.ParseFlags
	}{{"DontCopyRawMessage", jsoncolor.DontCopyRawMessage}, {"ZeroCopy", jsoncolor.ZeroCopy}} {
		flags := f.flags
		for _, tc := range tests {
			t.Run(f.name+"/"+tc.name, func(t *testing.T) {
				in := []byte(tc.doc)
				v, raw := tc.new()
				rest, err := jsoncolor.Parse(in, v, flags)
				require.NoError(t, err)
				r := raw()
				require.Equal(t, len(r), cap(r))
				require.Same(t, unsafe.SliceData(in[tc.at:]), unsafe.SliceData(r), "not the input itself")

				restBefore := string(rest)
				_ = append(r, `,"B":9`...)
				require.Equal(t, tc.doc, string(in), "input changed")
				require.Equal(t, restBefore, string(rest), "rest changed")
			})
		}
	}
}

// TestTokenizer_ValueAppend: a Tokenizer's Value points into its input,
// with a capacity of its length, so that appending to it doesn't write over
// the tokens after it, which Next reads (#157). That holds for every kind
// of token, and after Reset.
func TestTokenizer_ValueAppend(t *testing.T) {
	const doc = ` [1, -2.5e3, "a\\nb", true, false, null, {"k": [] }] `
	want := []string{
		"[", "1", ",", "-2.5e3", ",", `"a\\nb"`, ",", "true", ",", "false", ",", "null", ",",
		"{", `"k"`, ":", "[", "]", "}", "]",
	}
	in := []byte(doc)
	tok := jsoncolor.NewTokenizer(in)
	for round := range 2 {
		var got []string
		next := 0
		for tok.Next() {
			v := tok.Value
			require.Equal(t, len(v), cap(v))
			// In the input itself, after the previous token.
			off := int(uintptr(unsafe.Pointer(unsafe.SliceData(v))) - uintptr(unsafe.Pointer(unsafe.SliceData(in))))
			require.True(t, off >= next && off+len(v) <= len(in), "not the input itself: offset %d", off)
			next = off + len(v)
			got = append(got, string(v))
			_ = append(v, '9', '9')
		}
		require.NoError(t, tok.Err, "round %d", round)
		require.Equal(t, want, got, "round %d", round)
		require.Equal(t, doc, string(in), "input changed")
		tok.Reset(in)
	}
}

type (
	namedFloat64 float64
	namedFloat32 float32
)

// TestMarshal_UnsupportedFloatValue checks that the *UnsupportedValueError
// for NaN or an infinity holds the value in its own type, as encoding/json
// does (Go issue 81176). jsoncolor gave every
// float as a float64.
func TestMarshal_UnsupportedFloatValue(t *testing.T) {
	for _, v := range []any{
		math.NaN(),
		float32(math.NaN()),
		namedFloat64(math.Inf(1)),
		namedFloat32(math.Inf(-1)),
		[]float32{float32(math.Inf(1))},
		map[string]namedFloat64{"k": namedFloat64(math.NaN())},
		struct{ F namedFloat32 }{namedFloat32(math.NaN())},
	} {
		t.Run(fmt.Sprintf("%T", v), func(t *testing.T) {
			_, wantErr := stdjson.Marshal(v)
			_, err := jsoncolor.Marshal(v)
			var want, got *stdjson.UnsupportedValueError
			require.True(t, errors.As(wantErr, &want))
			require.ErrorAs(t, err, &got)
			require.Equal(t, want.Str, got.Str)
			require.Equal(t, want.Value.Type(), got.Value.Type())
			require.Equal(t, math.IsNaN(want.Value.Float()), math.IsNaN(got.Value.Float()))
			if !math.IsNaN(want.Value.Float()) {
				require.Equal(t, want.Value.Float(), got.Value.Float())
			}
		})
	}
}

// BenchmarkEncodeString measures string encoding on its own: plain ASCII,
// multibyte text, escape-heavy text and invalid UTF-8, each with and without
// HTML escaping. With -benchtime=100ms its ten cases take about a second, so
// it suits quick before/after comparisons of the string encoder; see
// scripts/benchcmp.sh.
func BenchmarkEncodeString(b *testing.B) {
	inputs := []struct {
		name string
		s    string
	}{
		{"ascii_short", "hello"},
		{"ascii_long", strings.Repeat("the quick brown fox jumps over the lazy dog ", 24)},
		{"multibyte", strings.Repeat("日本語のテキスト, ünïcödé, emoji 😀 ", 16)},
		{"escapes", strings.Repeat("<a href=\"x\">\t\"quoted\" & \\back\\</a>\n", 16)},
		{"invalid_utf8", strings.Repeat("valid text \xff\xfe broken \xc3 bytes ", 16)},
	}
	flagSets := []struct {
		name  string
		flags jsoncolor.AppendFlags
	}{
		{"html", jsoncolor.EscapeHTML},
		{"nohtml", 0},
	}

	for _, in := range inputs {
		for _, fs := range flagSets {
			b.Run(in.name+"/"+fs.name, func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(len(in.s)))
				buf := make([]byte, 0, 4*len(in.s)+16)
				var v interface{} = in.s // box once, so only the encoder is measured
				var err error
				for b.Loop() {
					if buf, err = jsoncolor.Append(buf[:0], v, fs.flags, nil, nil); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// TestUnmarshal_MapKey pins how map keys decode, as in Go 1.27's
// encoding/json (#107).
// TestUnmarshal_MapKeyMatchesStdlib compares many more keys with
// encoding/json directly.
func TestUnmarshal_MapKey(t *testing.T) {
	testCases := []struct {
		name string
		in   string
		dst  any // a pointer to a map
		want any // the map, if no error
		// For an *UnmarshalTypeError.
		errValue string
		errType  reflect.Type
	}{
		{name: "int-plus", in: `{"+1":1}`, dst: &map[int]int{}, want: map[int]int{1: 1}},
		{name: "int-leading-zero", in: `{"01":1}`, dst: &map[int]int{}, want: map[int]int{1: 1}},
		{name: "int-duplicate", in: `{"1":1,"01":2}`, dst: &map[int]int{}, want: map[int]int{1: 2}},
		{name: "int-null", in: `{"null":1}`, dst: &map[int]int{}, want: map[int]int{0: 1}},
		{name: "int-exponent", in: `{"1e2":1}`, dst: &map[int]int{}, errValue: "number 1e2", errType: reflect.TypeFor[int]()},
		{name: "int8-range", in: `{"300":1}`, dst: &map[int8]int{}, errValue: "number 300", errType: reflect.TypeFor[int8]()},
		{name: "uint8-negative", in: `{"-1":1}`, dst: &map[uint8]int{}, errValue: "number -1", errType: reflect.TypeFor[uint8]()},
		{name: "float64", in: `{"1.5":1}`, dst: &map[float64]int{}, want: map[float64]int{1.5: 1}},
		{name: "float32", in: `{"-0.25":1}`, dst: &map[float32]int{}, want: map[float32]int{-0.25: 1}},
		{name: "any", in: `{"1":1}`, dst: &map[any]int{}, want: map[any]int{"1": 1}},
		{name: "string-pointer", in: `{"a":1}`, dst: &map[*string]int{}, want: map[string]int{"a": 1}},
		{name: "bool-empty", in: `{}`, dst: &map[bool]int{}, want: map[bool]int{}},
		{name: "bool-null", in: `null`, dst: &map[bool]int{}, want: map[bool]int(nil)},
		{name: "bool", in: `{"true":1}`, dst: &map[bool]int{}, errValue: "string", errType: reflect.TypeFor[bool]()},
		{name: "struct", in: `{"a":1}`, dst: &map[struct{ A int }]int{}, errValue: "string", errType: reflect.TypeFor[struct{ A int }]()},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := jsoncolor.Unmarshal([]byte(tc.in), tc.dst)
			if tc.errType != nil {
				var ute *jsoncolor.UnmarshalTypeError
				require.ErrorAs(t, err, &ute)
				require.Equal(t, tc.errValue, ute.Value)
				require.Equal(t, tc.errType, ute.Type)
				return
			}
			require.NoError(t, err)
			got := reflect.ValueOf(tc.dst).Elem().Interface()
			if m, ok := got.(map[*string]int); ok {
				// Compare what the keys point to.
				deref := make(map[string]int, len(m))
				for k, v := range m {
					deref[*k] = v
				}
				got = deref
			}
			require.Equal(t, tc.want, got)
		})
	}
}

// nanKey is a float map key with MarshalText, as in Go's
// TestMarshalTextFloatMap: NaN keys aren't equal to themselves.
type nanKey float64

func (k nanKey) MarshalText() ([]byte, error) {
	return fmt.Appendf(nil, "K:%v", float64(k)), nil
}

// TestMarshal_MapNaNKey checks that a map whose keys aren't equal to
// themselves, such as NaN floats, is encoded with each key's value. They
// were looked up by key, which finds nothing for a NaN, and the encoder
// read a nil pointer.
func TestMarshal_MapNaNKey(t *testing.T) {
	m := map[nanKey]string{nanKey(math.NaN()): "a", nanKey(math.NaN()): "a", 1: "b"}
	for _, sorted := range []bool{true, false} {
		for _, colors := range []bool{false, true} {
			var buf bytes.Buffer
			enc := jsoncolor.NewEncoder(&buf)
			enc.SetSortMapKeys(sorted)
			if colors {
				enc.SetPalette(jsoncolor.DefaultPalette())
			}
			require.NoError(t, enc.Encode(m))
			got := buf.String()
			require.Equal(t, 2, strings.Count(got, `"K:NaN"`), got)
			require.Contains(t, got, `"b"`, got)
		}
	}

	// A NaN float key itself can't be written, as in encoding/json.
	_, err := jsoncolor.Marshal(map[any]int{math.NaN(): 1, math.NaN(): 2})
	var uve *jsoncolor.UnsupportedValueError
	require.ErrorAs(t, err, &uve)
	require.EqualError(t, err, "json: unsupported value: NaN")
}

// TestMarshal_MapBytesKey pins that a byte slice reached through a pointer
// or interface key is named in base64, as in Go 1.27's encoding/json,
// and that the result decodes back to the same map.
// TestMarshal_MapKeysMatchStdlib compares more such keys with
// encoding/json directly.
func TestMarshal_MapBytesKey(t *testing.T) {
	hi, other := []byte("hi"), []byte("\xfb\xff?>")
	in := map[*[]byte]int{&hi: 1, &other: 2}

	got, err := jsoncolor.Marshal(in)
	require.NoError(t, err)
	require.Equal(t, `{"+/8/Pg==":2,"aGk=":1}`, string(got))

	var out map[*[]byte]int
	require.NoError(t, jsoncolor.Unmarshal(got, &out))
	decoded := map[string]int{}
	for k, v := range out {
		decoded[string(*k)] = v
	}
	require.Equal(t, map[string]int{"hi": 1, "\xfb\xff?>": 2}, decoded)

	got, err = jsoncolor.Marshal(map[any]int{&hi: 1})
	require.NoError(t, err)
	require.Equal(t, `{"aGk=":1}`, string(got))

	// A nil slice is written as null, which is not a member name.
	var nilBytes []byte
	_, err = jsoncolor.Marshal(map[*[]byte]int{&nilBytes: 1})
	require.EqualError(t, err, "json: unsupported value: jsontext: object member name must be a string after offset 2")
}

// mapStringValues returns string-keyed maps of string, bool and []string
// values, including nil and empty maps, nil and empty slice values, and keys
// that need escaping.
func mapStringValues() []interface{} {
	return []interface{}{
		map[string]string(nil),
		map[string]string{},
		map[string]string{"a": "x"},
		map[string]string{"b": "2", "a": "1", "c": "3", "k\"q": "v\n", "<h>": "&"},
		map[string]bool(nil),
		map[string]bool{},
		map[string]bool{"t": true, "f": false, "m": true},
		map[string][]string(nil),
		map[string][]string{},
		map[string][]string{"empty": {}, "nil": nil, "two": {"x", "y"}, "one": {"z"}},
		struct {
			M map[string]string
			B map[string]bool
			S map[string][]string
		}{M: map[string]string{"k": "v"}, B: map[string]bool{"k": true}, S: map[string][]string{"k": {"a", "b"}}},
	}
}

// TestEncode_MapStringValues verifies that string-keyed maps of string, bool
// and []string encode exactly as encoding/json does, compact and indented,
// with sorted keys, and that unsorted output contains the same members.
func TestEncode_MapStringValues(t *testing.T) {
	for i, v := range mapStringValues() {
		t.Run(fmt.Sprintf("%d_%T", i, v), func(t *testing.T) {
			want, err := stdjson.Marshal(v)
			require.NoError(t, err)
			got, err := jsoncolor.Marshal(v)
			require.NoError(t, err)
			require.Equal(t, string(want), string(got))

			want, err = stdjson.MarshalIndent(v, "", "  ")
			require.NoError(t, err)
			got, err = jsoncolor.MarshalIndent(v, "", "  ")
			require.NoError(t, err)
			require.Equal(t, string(want), string(got))

			// Unsorted: the member order is not defined, but the output must
			// be valid JSON that decodes to the same value.
			buf := &bytes.Buffer{}
			enc := jsoncolor.NewEncoder(buf)
			require.NoError(t, enc.Encode(v))
			var back, wantBack interface{}
			require.NoError(t, stdjson.Unmarshal(buf.Bytes(), &back))
			require.NoError(t, stdjson.Unmarshal(want, &wantBack))
			require.Equal(t, wantBack, back)
		})
	}
}

// TestEncode_MapStringValues_NoAlloc verifies that encoding these maps into
// a buffer with spare capacity allocates nothing, sorted or not.
func TestEncode_MapStringValues_NoAlloc(t *testing.T) {
	values := []interface{}{
		map[string]string{"b": "2", "a": "1", "c": "3"},
		map[string]bool{"t": true, "f": false},
		map[string][]string{"two": {"x", "y"}, "one": {"z"}},
	}
	buf := make([]byte, 0, 4096)
	for _, v := range values {
		for _, flags := range []jsoncolor.AppendFlags{0, jsoncolor.SortMapKeys} {
			allocs := testing.AllocsPerRun(100, func() {
				var err error
				if buf, err = jsoncolor.Append(buf[:0], v, flags, nil, nil); err != nil {
					t.Fatal(err)
				}
			})
			require.Zero(t, allocs, "%T flags=%v", v, flags)
		}
	}
}

// maNaN is a float key type with MarshalText, so that a map may hold NaN
// keys, which aren't equal to themselves.
type maNaN float64

func (k maNaN) MarshalText() ([]byte, error) {
	return strconv.AppendFloat(nil, float64(k), 'g', -1, 64), nil
}

var _ encoding.TextMarshaler = maNaN(0)

// TestAppend_MapAllocs checks that encoding a map outside the encoder's
// fast paths allocates a few times per map, not per entry: its entries are
// read into slices made once for the map, rather than copied one by one by
// reflect (#100). A key named through MarshalText still costs its name.
func TestAppend_MapAllocs(t *testing.T) {
	type small struct {
		A int
		B string
	}
	const n = 64
	ms := map[string]int{}
	mi := map[int]int{}
	mp := map[string]*small{}
	mst := map[string]small{}
	mu := map[uint8]float64{}
	for i := range n {
		ms["k"+strconv.Itoa(i)] = i
		mi[i] = i
		mp["k"+strconv.Itoa(i)] = &small{A: i}
		mst["k"+strconv.Itoa(i)] = small{A: i, B: "b"}
		mu[uint8(i)] = float64(i)
	}
	mnan := map[maNaN]int{maNaN(math.NaN()): 1, maNaN(math.NaN()): 2, 3: 3}

	tests := []struct {
		name string
		v    any
		// max is the most allocations allowed, sorted or not.
		max float64
	}{
		{"map[string]int", ms, 7},
		{"map[int]int", mi, 7},
		{"map[string]*struct", mp, 7},
		{"map[string]struct", mst, 7},
		{"map[uint8]float64", mu, 7},
		// Each key's MarshalText output and name are memory of their own,
		// and the key is boxed to call the method: three per key, which
		// the 3 keys here keep small.
		{"map[MarshalText]int", mnan, 8 + 3*3},
	}
	for _, tc := range tests {
		for _, flags := range []jsoncolor.AppendFlags{0, jsoncolor.SortMapKeys} {
			t.Run(tc.name+"/"+strconv.Itoa(int(flags)), func(t *testing.T) {
				buf := make([]byte, 0, 1<<16)
				allocs := testing.AllocsPerRun(20, func() {
					if _, err := jsoncolor.Append(buf[:0], tc.v, flags, nil, nil); err != nil {
						t.Fatal(err)
					}
				})
				require.LessOrEqual(t, allocs, tc.max)
			})
		}
	}
}

// BenchmarkEncodeMap measures encoding maps outside the encoder's fast
// paths, of 64 entries, sorted and not, into a reused buffer.
func BenchmarkEncodeMap(b *testing.B) {
	type small struct {
		A int
		B string
	}
	const n = 64
	ms := map[string]int{}
	mi := map[int]int{}
	mp := map[string]*small{}
	mst := map[string]small{}
	for i := range n {
		ms["k"+strconv.Itoa(i)] = i
		mi[i*7919] = i
		mp["k"+strconv.Itoa(i)] = &small{A: i}
		mst["k"+strconv.Itoa(i)] = small{A: i, B: "b"}
	}
	inputs := []struct {
		name string
		v    any
	}{{"string-int", ms}, {"int-int", mi}, {"string-ptr", mp}, {"string-struct", mst}}
	for _, in := range inputs {
		for _, f := range []struct {
			name  string
			flags jsoncolor.AppendFlags
		}{{"unsorted", 0}, {"sorted", jsoncolor.SortMapKeys}} {
			b.Run(in.name+"/"+f.name, func(b *testing.B) {
				b.ReportAllocs()
				buf := make([]byte, 0, 8192)
				for b.Loop() {
					var err error
					buf, err = jsoncolor.Append(buf[:0], in.v, f.flags, nil, nil)
					if err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// These tests pin the messages of errors, without comparing against
// encoding/json.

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

// TestMarshal_UnsupportedErrors verifies that an invalid Number and
// errors.ErrUnsupported from a marshaling method fail with Go 1.27's
// encoding/json errors.
func TestMarshal_UnsupportedErrors(t *testing.T) {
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

// TestMarshal_InvalidOutputSyntaxErrors verifies that invalid MarshalJSON
// output and RawMessage values fail with Go 1.27's encoding/json
// *SyntaxError message and offset.
func TestMarshal_InvalidOutputSyntaxErrors(t *testing.T) {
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

type cycNode struct{ Next *cycNode }

// TestMarshal_CycleValue verifies that a cyclic value fails with an
// *UnsupportedValueError whose Value is the pointer, map or slice found
// again, as in Go 1.27.5's encoding/json (#167), whatever encoding/json
// is built in: Go 1.27.0 to 1.27.4's default one leaves Value unset.
func TestMarshal_CycleValue(t *testing.T) {
	node := &cycNode{}
	node.Next = node
	m := map[string]any{}
	m["self"] = m
	s := make([]any, 1, 4)
	s[0] = s[:1:1] // a self-referential slice whose element has a smaller capacity

	tests := []struct {
		name string
		v    any
		want reflect.Value
	}{
		{"pointer", node, reflect.ValueOf(node)},
		{"map", m, reflect.ValueOf(m)},
		{"slice", s, reflect.ValueOf(s[:1:1])},
	}
	// Cycles are looked for only past depth 1000. At the depths from where
	// that starts, s itself, of capacity 4, is the first of its aliases
	// looked at, and the alias of capacity 1 in it the one found again.
	for depth := 998; depth <= 1002; depth++ {
		var v any = s
		for range depth {
			v = []any{v}
		}
		tests = append(tests, struct {
			name string
			v    any
			want reflect.Value
		}{fmt.Sprintf("slice_at_%d", depth), v, reflect.ValueOf(s[:1:1])})
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := jsoncolor.Marshal(tc.v)
			var uv *jsoncolor.UnsupportedValueError
			require.ErrorAs(t, err, &uv)
			require.Equal(t, "encountered a cycle via "+tc.want.Type().String(), uv.Str)
			require.True(t, uv.Value.IsValid(), "Value set")
			require.Equal(t, tc.want.Type(), uv.Value.Type())
			require.Equal(t, tc.want.UnsafePointer(), uv.Value.UnsafePointer())
			if tc.want.Kind() == reflect.Slice {
				require.Equal(t, tc.want.Len(), uv.Value.Len())
				require.Equal(t, tc.want.Cap(), uv.Value.Cap())
			}
		})
	}
}

// pcP is a pointer type that refers to itself.
type pcP *pcP

// pcA to pcD are pointer types that refer to each other in a cycle of four.
type (
	pcA *pcB
	pcB *pcC
	pcC *pcD
	pcD *pcA
)

// pcChain returns 1 behind n distinct pointers, each held by an any.
func pcChain(n int) any { return pcChainAround(1, n) }

// pcChainAround returns v behind n distinct pointers, each held by an any.
func pcChainAround(v any, n int) any {
	for range n {
		x := v
		v = &x
	}
	return v
}

// pcNest returns v inside n arrays.
func pcNest(v any, n int) any {
	for range n {
		v = []any{v}
	}
	return v
}

// TestMarshal_ShallowPointerCycle verifies that a value that contains itself
// through pointers and interfaces alone fails with an *UnsupportedValueError
// at any depth, as it did in v0.10.2. Such a cycle opens no JSON objects or
// arrays, and Go 1.27's encoding/json looks for cycles only past 1000 of
// them, so it overflows the stack, which ends the process; past that depth,
// TestMarshal_DepthMatchesStdlib checks that jsoncolor fails as it does.
func TestMarshal_ShallowPointerCycle(t *testing.T) {
	var selfAny any
	selfAny = &selfAny
	var selfP pcP
	selfP = &selfP
	var pingAny, pongAny any
	pingAny, pongAny = &pongAny, &pingAny
	var viaPtr any
	ptr := &viaPtr
	viaPtr = &ptr

	tests := []struct {
		name    string
		v       any
		wantVia string
	}{
		{"any", selfAny, "*interface {}"},
		{"any_value_ptr", selfAny, "*interface {}"},
		{"any_pointer", &selfAny, "*interface {}"},
		{"named_pointer", selfP, "jsoncolor_test.pcP"},
		{"mutual", pingAny, "*interface {}"},
		{"pointer_to_pointer", viaPtr, "**interface {}"},
		{"in_struct", struct{ A any }{selfAny}, "*interface {}"},
		{"in_slice", []any{1, selfAny}, "*interface {}"},
		{"in_map", map[string]any{"x": selfAny}, "*interface {}"},
		{"nested", pcNest(selfAny, 999), "*interface {}"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := jsoncolor.Marshal(tc.v)
			var uv *jsoncolor.UnsupportedValueError
			require.ErrorAs(t, err, &uv)
			require.Equal(t, "encountered a cycle via "+tc.wantVia, uv.Str)
			require.True(t, uv.Value.IsValid(), "Value set")
			require.Equal(t, tc.wantVia, uv.Value.Type().String())
			if tc.name == "any_value_ptr" {
				require.Equal(t, unsafe.Pointer(&selfAny), uv.Value.UnsafePointer())
			}

			var buf bytes.Buffer
			enc := jsoncolor.NewEncoder(&buf)
			enc.SetPalette(jsoncolor.DefaultPalette())
			enc.SetIndent("", "  ")
			require.ErrorAs(t, enc.Encode(tc.v), &uv)
			require.Equal(t, "encountered a cycle via "+tc.wantVia, uv.Str)

			// The Encoder still works.
			buf.Reset()
			require.NoError(t, enc.Encode([]int{1}))
		})
	}
}

// TestMarshal_ShallowPointerChain verifies that a long chain of distinct
// pointers that isn't a cycle still encodes at shallow depth, as in
// encoding/json, up to the 8191 pointers in a row past which jsoncolor gives
// up rather than risk a cycle it can't see.
func TestMarshal_ShallowPointerChain(t *testing.T) {
	got, err := jsoncolor.Marshal(pcChain(8190))
	require.NoError(t, err)
	require.Equal(t, "1", string(got))

	// An array between two chains starts the count again.
	got, err = jsoncolor.Marshal(pcChainAround([]any{pcChain(8000)}, 8000))
	require.NoError(t, err)
	require.Equal(t, "[1]", string(got))

	got, err = jsoncolor.Marshal(map[string]any{"a": pcChain(8000), "b": pcChain(8000)})
	require.NoError(t, err)
	require.Equal(t, `{"a":1,"b":1}`, string(got))

	_, err = jsoncolor.Marshal(pcChain(8191))
	var uv *jsoncolor.UnsupportedValueError
	require.ErrorAs(t, err, &uv)
	require.Equal(t, "jsoncolor: too many pointers in a row", uv.Str)

	_, err = jsoncolor.Marshal(pcChain(9000))
	require.ErrorAs(t, err, &uv)
	require.Equal(t, "jsoncolor: too many pointers in a row", uv.Str)
	require.False(t, uv.Value.IsValid(), "Value unset")
}

// TestMarshal_MapKeyPointerCycle verifies that a map key that refers to
// itself through pointers and interfaces alone fails as such a value does,
// where encoding/json follows it until the stack overflows, and that a long
// chain of distinct pointers in a key is followed as in a value.
func TestMarshal_MapKeyPointerCycle(t *testing.T) {
	var selfAny any
	selfAny = &selfAny
	var selfP pcP
	selfP = &selfP
	var a pcA
	var b pcB
	var c pcC
	var d pcD
	a, b, c, d = &b, &c, &d, &a

	tests := []struct {
		name    string
		v       any
		wantVia string
	}{
		{"named_pointer", map[pcP]int{selfP: 1}, "jsoncolor_test.pcP"},
		// 8190 isn't a multiple of 4: the cycle is named from the key in.
		{"cycle_of_four", map[pcA]int{a: 1}, "jsoncolor_test.pcA"},
		{"any", map[any]int{selfAny: 1}, "*interface {}"},
		{"any_nested", struct{ M map[any]int }{map[any]int{"a": 1, selfAny: 2}}, "*interface {}"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := jsoncolor.Marshal(tc.v)
			var uv *jsoncolor.UnsupportedValueError
			require.ErrorAs(t, err, &uv)
			require.Equal(t, "encountered a cycle via "+tc.wantVia, uv.Str)
			require.True(t, uv.Value.IsValid(), "Value set")
		})
	}

	got, err := jsoncolor.Marshal(map[any]int{pcChain(8190): 1})
	require.NoError(t, err)
	require.Equal(t, `{"1":1}`, string(got))

	_, err = jsoncolor.Marshal(map[any]int{pcChain(8191): 1})
	var uv *jsoncolor.UnsupportedValueError
	require.ErrorAs(t, err, &uv)
	require.Equal(t, "jsoncolor: too many pointers in a row", uv.Str)
}
