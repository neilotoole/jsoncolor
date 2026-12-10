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
		{"escaped-names", `{"A":1,"N":2,"B":3}`, func() any { return new(pos2) }},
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
