package jsoncolor_test

// These omitzero tests check jsoncolor on its own, not against
// encoding/json, so they also run with GOEXPERIMENT=nojsonv2, where
// jsoncolor keeps Go 1.27's default behavior (#98). The comparison tests
// are in omitzero_jsonv2_test.go.

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// zPtr reports zero through a pointer-receiver IsZero.
type zPtr struct{ N int }

func (p *zPtr) IsZero() bool { return p.N < 0 }

type zInner struct {
	A int `json:"a,omitzero"`
	B int `json:"b"`
}

// zKeep has a pointer-receiver IsZero that keeps its receiver, as a method
// may: the receiver must stay valid afterwards.
type zKeep map[string]int

var zKept []*zKeep

func (k *zKeep) IsZero() bool { zKept = append(zKept, k); return false }

// zKeepHolder is pointer-shaped: a map value of its type is passed to the
// encoder as the value itself, in a stack slot, not by address.
type zKeepHolder struct {
	K zKeep `json:"k,omitzero"`
}

// TestMarshal_OmitZeroIsZeroReceiverOutlives verifies that a pointer-receiver
// IsZero on a pointer-shaped map value is called on a heap copy, as in
// encoding/json, not on the encoder's stack slot for the value, which a
// receiver it kept would point into after the encoder returned.
func TestMarshal_OmitZeroIsZeroReceiverOutlives(t *testing.T) {
	marshalers := map[string]func(any) ([]byte, error){
		"Marshal": jsoncolor.Marshal,
		"colored": func(v any) ([]byte, error) {
			return jsoncolor.Append(nil, v, jsoncolor.SortMapKeys, jsoncolor.DefaultColors(), nil)
		},
		"indented": func(v any) ([]byte, error) { return jsoncolor.MarshalIndent(v, "", "  ") },
	}
	for name, marshal := range marshalers {
		t.Run(name, func(t *testing.T) {
			zKept = nil
			for _, v := range []any{
				map[string]zKeepHolder{"a": {zKeep{"one": 1}}},
				map[string]zKeepHolder{"a": {zKeep{"two": 2}}},
				map[string][1]zKeepHolder{"a": {{zKeep{"three": 3}}}},
			} {
				_, err := marshal(v)
				require.NoError(t, err)
			}
			require.Len(t, zKept, 3)
			require.Equal(t, zKeep{"one": 1}, *zKept[0])
			require.Equal(t, zKeep{"two": 2}, *zKept[1])
			require.Equal(t, zKeep{"three": 3}, *zKept[2])
			require.NotSame(t, zKept[0], zKept[1])
		})
	}
}

// zHidden has an unexported field tagged omitzero, which is never encoded,
// beside a large field that is not encoded either.
type zHidden struct {
	Big  [1 << 16]byte `json:"-"`
	priv zPtr          `json:",omitzero"` //nolint:govet // deliberately tagged; never encoded
}

// zPtrHolder holds a pointer-receiver IsZero field tagged omitzero.
type zPtrHolder struct {
	P zPtr `json:"p,omitzero"`
}

// zEmptyArray holds zPtrHolder only in an array with no elements.
type zEmptyArray struct {
	Big   [1 << 16]byte `json:"-"`
	Empty [0]zPtrHolder
}

// zDroppedEmbed embeds the unexported zPtr with a JSON name and omitzero:
// encoding/json drops such a field, since it would call its IsZero.
type zDroppedEmbed struct {
	Big  [1 << 16]byte `json:"-"`
	zPtr `json:"p,omitzero"`
}

// zMarshaled has a value-receiver MarshalJSON, which encodes it instead of
// its fields; zMarshaledPlain is the same without omitzero.
type (
	zMarshaled struct {
		H zPtrHolder
	}
	zMarshaledPlain struct {
		H struct{ P zPtr }
	}
)

var zMarshaledJSON = []byte(`{}`)

func (zMarshaled) MarshalJSON() ([]byte, error)      { return zMarshaledJSON, nil }
func (zMarshaledPlain) MarshalJSON() ([]byte, error) { return zMarshaledJSON, nil }

// TestMarshal_OmitZeroNoCopyWhenUnused verifies that a value is not copied
// for a pointer-receiver IsZero that encoding it never calls: on a field
// that is unexported, in an array with no elements, on an unexported
// embedded field that is dropped, or in a value its MarshalJSON encodes.
func TestMarshal_OmitZeroNoCopyWhenUnused(t *testing.T) {
	buf := make([]byte, 0, 64)
	allocs := func(v any) float64 {
		return testing.AllocsPerRun(20, func() {
			var err error
			buf, err = jsoncolor.Append(buf[:0], v, 0, nil, nil)
			require.NoError(t, err)
		})
	}

	for name, v := range map[string]any{
		"unexported":          zHidden{},
		"empty_array":         zEmptyArray{},
		"dropped_embed":       zDroppedEmbed{},
		"unexported_in_array": [1]zHidden{},
	} {
		t.Run(name, func(t *testing.T) {
			require.Zero(t, allocs(v))
		})
	}
	t.Run("marshal_json", func(t *testing.T) {
		require.Equal(t, allocs(zMarshaledPlain{}), allocs(zMarshaled{}))
	})

	_ = zHidden{}.priv
}

// TestMarshal_OmitZeroAllocs verifies that omitzero adds no allocations for
// fields checked through a value-receiver IsZero or by kind.
func TestMarshal_OmitZeroAllocs(t *testing.T) {
	v := &struct {
		T   time.Time `json:"t,omitzero"`
		F   float64   `json:"f,omitzero"`
		F32 float32   `json:"f32,omitzero"`
		I8  int8      `json:"i8,omitzero"`
		I32 int32     `json:"i32,omitzero"`
		U16 uint16    `json:"u16,omitzero"`
	}{T: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), F: 1, F32: 1, I8: 1, I32: 1, U16: 1}
	buf := make([]byte, 0, 256)
	for _, x := range []any{v, *v} {
		allocs := testing.AllocsPerRun(100, func() {
			buf, _ = jsoncolor.Append(buf[:0], x, 0, nil, nil)
		})
		require.Zero(t, allocs)
	}
}

// BenchmarkEncodeOmitZero measures structs whose fields are tagged omitzero,
// each kind of check once, against the same fields tagged omitempty.
func BenchmarkEncodeOmitZero(b *testing.B) {
	type zeroFields struct {
		T   time.Time `json:"t,omitzero"`
		P   zPtr      `json:"p,omitzero"`
		F   float64   `json:"f,omitzero"`
		I32 int32     `json:"i32,omitzero"`
		S   string    `json:"s,omitzero"`
		Sl  []int     `json:"sl,omitzero"`
		St  zInner    `json:"st,omitzero"`
	}
	type emptyFields struct {
		T   time.Time `json:"t,omitempty"`
		P   zPtr      `json:"p,omitempty"`
		F   float64   `json:"f,omitempty"`
		I32 int32     `json:"i32,omitempty"`
		S   string    `json:"s,omitempty"`
		Sl  []int     `json:"sl,omitempty"`
		St  zInner    `json:"st,omitempty"`
	}
	t := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	inputs := []struct {
		name string
		v    any
	}{
		{"omitzero/set", &zeroFields{T: t, P: zPtr{1}, F: 1, I32: 1, S: "s", Sl: []int{1}, St: zInner{A: 1}}},
		{"omitzero/zero", &zeroFields{}},
		{"omitempty/set", &emptyFields{T: t, P: zPtr{1}, F: 1, I32: 1, S: "s", Sl: []int{1}, St: zInner{A: 1}}},
		{"omitempty/zero", &emptyFields{}},
	}
	for _, in := range inputs {
		b.Run(in.name, func(b *testing.B) {
			b.ReportAllocs()
			buf := make([]byte, 0, 512)
			for b.Loop() {
				var err error
				buf, err = jsoncolor.Append(buf[:0], in.v, 0, nil, nil)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// zCount has a pointer-receiver IsZero that increments its receiver and
// reports non-zero, so the output shows which memory the method ran on.
type zCount int

func (c *zCount) IsZero() bool { *c++; return false }

type zCountInner struct {
	C zCount `json:",omitzero"`
}

type zCountOuter struct{ *zCountInner }

// zCountBoth has both options: encoding/json calls IsZero first, so it runs
// (and writes) even though the value is empty.
type zCountBoth struct {
	C zCount `json:"c,omitempty,omitzero"`
}

type zCountNested struct {
	A, B zCountInner
	C    zCount `json:",omitzero"`
}

// TestMarshal_OmitZeroCopiesOnce verifies that a value holding pointer-
// receiver IsZero fields by value is copied once per encode, as in
// encoding/json, not once per struct inside it.
func TestMarshal_OmitZeroCopiesOnce(t *testing.T) {
	var one [1]zCountInner
	var many [64]zCountInner
	var nested zCountNested
	// plainNested has zCountNested's layout, with plain ints.
	type plainInner struct {
		C int `json:",omitzero"`
	}
	type plainNested struct {
		A, B plainInner
		C    int `json:",omitzero"`
	}
	m := make(map[string]zCountNested, 64)
	plain := make(map[string]plainNested, 64)
	for i := range 64 {
		m[strconv.Itoa(i)] = zCountNested{}
		plain[strconv.Itoa(i)] = plainNested{}
	}
	buf := make([]byte, 0, 1<<14)
	allocs := func(v any) float64 {
		return testing.AllocsPerRun(50, func() {
			var err error
			buf, err = jsoncolor.Append(buf[:0], v, 0, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
		})
	}
	var vOne, vMany, vNested any = one, many, nested
	require.Equal(t, allocs(vOne), allocs(vMany), "array of 1 vs 64 by value")
	require.LessOrEqual(t, allocs(vNested), float64(1), "nested structs by value")
	// Each map value is copied out of the map by reflect, for any value
	// type; the structs inside it must add no copies of their own.
	var vMap, vPlain any = m, plain
	require.Equal(t, allocs(vPlain), allocs(vMap), "map values")
}
