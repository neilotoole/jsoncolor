//go:build goexperiment.jsonv2

package jsoncolor_test

import (
	stdjson "encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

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
