package jsoncolor_test

import (
	"bytes"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// TestUnmarshal_MapKey pins how map keys decode, as in Go 1.27's
// encoding/json (#107), in both experiment modes.
// TestUnmarshal_MapKeyMatchesStdlib compares many more keys with
// encoding/json directly, under the jsonv2 experiment.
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
				enc.SetColors(jsoncolor.DefaultColors())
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
// or interface key is named in base64, as in Go 1.27's encoding/json, in
// both experiment modes, and that the result decodes back to the same map.
// TestMarshal_MapKeysMatchStdlib compares more such keys with
// encoding/json directly, under the jsonv2 experiment.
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
