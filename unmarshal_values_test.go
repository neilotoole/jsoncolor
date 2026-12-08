package jsoncolor_test

import (
	"encoding/json"
	"errors"
	"strconv"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// These tests pin values that Unmarshal decodes as Go 1.27's encoding/json
// does by default, in both experiment modes (#98, #107).
// TestUnmarshal_LegacyOptionsMatchStdlib compares the same cases with
// encoding/json directly, under the jsonv2 experiment.

// nullJSON has a pointer-receiver UnmarshalJSON that records what it got.
type nullJSON struct{ Got string }

func (n *nullJSON) UnmarshalJSON(b []byte) error { n.Got = string(b); return nil }

// TestUnmarshal_NullCallsUnmarshalJSON checks that null is passed to the
// pointer-receiver UnmarshalJSON of a value that isn't a pointer, at the top
// level, as a field, and as an element, and that a pointer is still set to
// nil without calling it.
func TestUnmarshal_NullCallsUnmarshalJSON(t *testing.T) {
	var v nullJSON
	require.NoError(t, jsoncolor.Unmarshal([]byte(`null`), &v))
	require.Equal(t, "null", v.Got)

	var s struct {
		V nullJSON
		P *nullJSON
	}
	s.P = &nullJSON{Got: "orig"}
	require.NoError(t, jsoncolor.Unmarshal([]byte(`{"V":null,"P":null}`), &s))
	require.Equal(t, "null", s.V.Got)
	require.Nil(t, s.P)

	a := []nullJSON{{Got: "orig"}}
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[null]`), &a))
	require.Equal(t, []nullJSON{{Got: "null"}}, a)
}

// TestUnmarshal_ShortArrayZeroesRest checks that a JSON array shorter than
// a Go array leaves the rest of it zero.
func TestUnmarshal_ShortArrayZeroesRest(t *testing.T) {
	a := [3]int{7, 8, 9}
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[1]`), &a))
	require.Equal(t, [3]int{1, 0, 0}, a)

	require.NoError(t, jsoncolor.Unmarshal([]byte(`[ ]`), &a))
	require.Equal(t, [3]int{}, a)

	type pair struct{ A, B int }
	p := [2]pair{{1, 2}, {3, 4}}
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[{"A":9}]`), &p))
	require.Equal(t, [2]pair{{9, 2}, {0, 0}}, p)

	one, two := 1, 2
	ptrs := [2]*int{&one, &two}
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[null]`), &ptrs))
	require.Equal(t, [2]*int{nil, nil}, ptrs)
}

// TestUnmarshal_EmptyArrayNewSlice checks that an empty JSON array makes a
// new empty slice, not the old one cut to length 0, and that a shorter
// non-empty one still reuses the old backing array.
func TestUnmarshal_EmptyArrayNewSlice(t *testing.T) {
	s := []int{1, 2, 3}
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[]`), &s))
	require.NotNil(t, s)
	require.Empty(t, s)
	require.Zero(t, cap(s))

	s = []int{1, 2, 3}
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[5]`), &s))
	require.Equal(t, []int{5}, s)
	require.Equal(t, 3, cap(s))
}

// TestUnmarshal_AnyHoldingNilPointer checks that an interface holding a nil
// pointer is decoded into as if it were nil.
func TestUnmarshal_AnyHoldingNilPointer(t *testing.T) {
	type pair struct{ A, B int }
	for in, want := range map[string]any{
		`{"B":2}`: map[string]any{"B": float64(2)},
		`[1]`:     []any{float64(1)},
		`"s"`:     "s",
		`null`:    nil,
	} {
		var v any = (*pair)(nil)
		require.NoError(t, jsoncolor.Unmarshal([]byte(in), &v), in)
		require.Equal(t, want, v, in)

		// A named empty interface is decoded as any is.
		var named payloadAny = (*pair)(nil)
		require.NoError(t, jsoncolor.Unmarshal([]byte(in), &named), in)
		require.Equal(t, payloadAny(want), named, in)
	}

	// An interface with methods can't hold what it would decode to, so a
	// nil pointer in it is an *UnmarshalTypeError, not an
	// *InvalidUnmarshalError.
	var m methodIface = (*methodPair)(nil)
	var te *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(`{"A":2}`), &m), &te)
}

// payloadAny is a named empty interface.
type payloadAny any

type methodIface interface{ M() }

type methodPair struct{ A int }

func (*methodPair) M() {}

// TestUnmarshal_QuotedNumber checks that a JSON string holding a valid
// number decodes into a Number, and that any other string is an
// *UnmarshalTypeError naming the string as it is in the input, wrapping
// strconv.ErrSyntax.
func TestUnmarshal_QuotedNumber(t *testing.T) {
	for in, want := range map[string]jsoncolor.Number{
		`"1.5"`:  "1.5",
		`"-2e3"`: "-2e3",
		`"0"`:    "0",
	} {
		var n jsoncolor.Number
		require.NoError(t, jsoncolor.Unmarshal([]byte(in), &n), in)
		require.Equal(t, want, n, in)
	}

	for _, in := range []string{`"abc"`, `""`, `" 1"`, `"01"`, `"1 "`, `"-"`, `"1."`} {
		var n jsoncolor.Number
		err := jsoncolor.Unmarshal([]byte(in), &n)
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, err, &te, in)
		require.Equal(t, "string "+in, te.Value, in)
		require.True(t, errors.Is(err, strconv.ErrSyntax), in)
		require.Empty(t, n, in)
	}
}

// TestUnmarshal_StringTaggedNumber checks that a Number field with the
// string option takes null or one JSON string holding a number, as
// encoding/json does in Go 1.27, and not a number quoted twice or a bare
// number.
func TestUnmarshal_StringTaggedNumber(t *testing.T) {
	type tagged struct {
		N jsoncolor.Number `json:",string"`
	}
	type taggedPtr struct {
		N *jsoncolor.Number `json:",string"`
	}

	var v tagged
	require.NoError(t, jsoncolor.Unmarshal([]byte(`{"N":"12"}`), &v))
	require.Equal(t, jsoncolor.Number("12"), v.N)
	var vp taggedPtr
	require.NoError(t, jsoncolor.Unmarshal([]byte(`{"N":"12"}`), &vp))
	require.Equal(t, jsoncolor.Number("12"), *vp.N)

	for _, in := range []string{`{"N":"\"12\""}`, `{"N":12}`, `{"N":"abc"}`, `{"N":"null"}`} {
		v := tagged{N: "9"}
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, jsoncolor.Unmarshal([]byte(in), &v), &te, in)
		require.Equal(t, jsoncolor.Number("9"), v.N, in)

		n := jsoncolor.Number("9")
		vp := taggedPtr{N: &n}
		require.ErrorAs(t, jsoncolor.Unmarshal([]byte(in), &vp), &te, in)
		require.Equal(t, jsoncolor.Number("9"), *vp.N, in)
	}
}

// TestParse_DontCopyQuotedNumber checks that with DontCopyNumber, a Number
// decoded from a JSON string without escapes shares the input's memory,
// as one decoded from a JSON number does.
func TestParse_DontCopyQuotedNumber(t *testing.T) {
	for _, in := range []string{`12.5`, `"12.5"`} {
		b := []byte(in)
		var n json.Number
		_, err := jsoncolor.Parse(b, &n, jsoncolor.DontCopyNumber)
		require.NoError(t, err, in)
		require.Equal(t, json.Number("12.5"), n, in)
		start := uintptr(unsafe.Pointer(&b[0]))
		data := uintptr(unsafe.Pointer(unsafe.StringData(string(n))))
		require.True(t, data >= start && data < start+uintptr(len(b)), "%s: Number not in the input", in)
	}
}

// valueJSONByte and valueTextByte are byte types whose value-receiver
// methods record what they're called with.
type (
	valueJSONByte byte
	valueTextByte byte
)

var byteElemCalls []string

func (valueJSONByte) UnmarshalJSON(b []byte) error {
	byteElemCalls = append(byteElemCalls, "json:"+string(b))
	return nil
}

func (valueTextByte) UnmarshalText(b []byte) error {
	byteElemCalls = append(byteElemCalls, "text:"+string(b))
	return nil
}

// TestUnmarshal_ByteElemValueMethods checks that decoding a JSON array into
// a slice of a byte type calls the type's value-receiver UnmarshalJSON or
// UnmarshalText for each element, as encoding/json does, instead of
// panicking (#119).
func TestUnmarshal_ByteElemValueMethods(t *testing.T) {
	byteElemCalls = nil
	var j []valueJSONByte
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[1,null,"x"]`), &j))
	require.Len(t, j, 3)
	require.Equal(t, []string{"json:1", "json:null", `json:"x"`}, byteElemCalls)

	byteElemCalls = nil
	var x []valueTextByte
	require.NoError(t, jsoncolor.Unmarshal([]byte(`["a","b\n"]`), &x))
	require.Len(t, x, 2)
	require.Equal(t, []string{"text:a", "text:b\n"}, byteElemCalls)
}
