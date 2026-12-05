// These tests compare with encoding/json as backed by json/v2, the Go 1.27
// default that jsoncolor tracks; with GOEXPERIMENT=nojsonv2 it differs.

//go:build goexperiment.jsonv2

package jsoncolor_test

import (
	"bytes"
	stdjson "encoding/json"
	"math"
	"regexp"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

// zP reports zero through a value-receiver IsZero: it is zero when Scale is
// nil, even if other fields are set. This is the shape from issue #88.
type zP struct {
	Scale *int64 `json:"scale,omitempty"`
	Name  string `json:"name,omitempty"`
}

func (p zP) IsZero() bool { return p.Scale == nil }

// zPtr reports zero through a pointer-receiver IsZero.
type zPtr struct{ N int }

func (p *zPtr) IsZero() bool { return p.N < 0 }

// zIface is an interface type that includes IsZero.
type zIface interface{ IsZero() bool }

type zInner struct {
	A int `json:"a,omitzero"`
	B int `json:"b"`
}

type zOuter struct {
	*zInner
	C int `json:"c,omitzero"`
}

// zMut has a pointer-receiver IsZero that writes to its receiver, as one
// that locks a mutex does.
type zMut struct {
	mu sync.Mutex
	N  int
}

func (z *zMut) IsZero() bool {
	z.mu.Lock()
	defer z.mu.Unlock()
	return z.N == 0
}

type zMutHolder struct {
	C zMut `json:"c,omitzero"`
}

// zHolder holds a pointer-receiver IsZero field, to be reached both
// addressably (in a slice) and not (by value) within one struct.
type zHolder struct {
	P zPtr `json:"p,omitzero"`
}

// Unexported types for embedding under a JSON name, which encoding/json
// drops when it would have to call their methods, or when they are not
// structs.
type (
	zEmbInt   int
	zEmbValue struct{ N int }
	zEmbPtr   struct{ N int }
	zEmbPlain struct{ N int }
)

func (z zEmbValue) IsZero() bool { return z.N == 0 }

func (z *zEmbPtr) IsZero() bool { return z.N == 0 }

// Unexported types with marshaling methods, which encoding/json drops when
// they are embedded under a JSON name, tagged omitzero or not.
type (
	zEmbUnmarshal struct{ N int }
	zEmbPtrJSON   struct{ N int }
)

func (z *zEmbUnmarshal) UnmarshalText([]byte) error { return nil }

func (*zEmbPtrJSON) MarshalJSON() ([]byte, error) { return []byte(`"m"`), nil }

// omitZeroCases returns the values TestMarshal_OmitZeroMatchesStdlib encodes.
func omitZeroCases() []struct {
	name string
	v    any
} {
	one := int64(1)
	var nilZPtr *zPtr
	return []struct {
		name string
		v    any
	}{
		// Issue #88: a nil pointer, and a non-nil pointer whose IsZero is true.
		{"issue88/nil", struct {
			TZ *zP `json:"omitzero_ptr,omitzero"`
		}{}},
		{"issue88/IsZero_true", struct {
			TZ *zP `json:"omitzero_ptr,omitzero"`
		}{TZ: &zP{Name: "x"}}},
		{"issue88/IsZero_false", struct {
			TZ *zP `json:"omitzero_ptr,omitzero"`
		}{TZ: &zP{Scale: &one}}},
		{"IsZero/value_receiver", struct {
			P zP `json:"p,omitzero"`
		}{P: zP{Name: "set but zero"}}},
		{"IsZero/ptr_receiver_unaddressable_zero", struct {
			P zPtr `json:"p,omitzero"`
		}{P: zPtr{N: -1}}},
		{"IsZero/ptr_receiver_unaddressable_nonzero", struct {
			P zPtr `json:"p,omitzero"`
		}{}},
		{"IsZero/ptr_receiver_addressable", &struct {
			P zPtr `json:"p,omitzero"`
		}{P: zPtr{N: -1}}},
		{"IsZero/interface_nil", struct {
			I zIface `json:"i,omitzero"`
		}{}},
		{"IsZero/interface_nil_pointer", struct {
			I zIface `json:"i,omitzero"`
		}{I: nilZPtr}},
		{"IsZero/interface_value", struct {
			I zIface `json:"i,omitzero"`
		}{I: zP{}}},
		{"IsZero/time_zero", struct {
			T time.Time `json:"t,omitzero"`
		}{}},
		{"IsZero/time_set", struct {
			T time.Time `json:"t,omitzero"`
		}{T: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)}},
		{"kinds/zero", struct {
			I   int             `json:"i,omitzero"`
			I8  int8            `json:"i8,omitzero"`
			U16 uint16          `json:"u16,omitzero"`
			U64 uint64          `json:"u64,omitzero"`
			F   float64         `json:"f,omitzero"`
			F32 float32         `json:"f32,omitzero"`
			S   string          `json:"s,omitzero"`
			B   bool            `json:"b,omitzero"`
			P   *int            `json:"p,omitzero"`
			Sl  []int           `json:"sl,omitzero"`
			M   map[string]int  `json:"m,omitzero"`
			A   [2]int          `json:"a,omitzero"`
			St  struct{ X int } `json:"st,omitzero"`
			Any any             `json:"any,omitzero"`
		}{}},
		{"kinds/negative_zero", struct {
			NegZero   float64 `json:"negzero,omitzero"`
			NegZero32 float32 `json:"negzero32,omitzero"`
		}{NegZero: math.Copysign(0, -1), NegZero32: float32(math.Copysign(0, -1))}},
		{"kinds/nonzero", struct {
			F        float64         `json:"f,omitzero"`
			EmptySl  []int           `json:"emptysl,omitzero"`
			EmptyMap map[string]int  `json:"emptymap,omitzero"`
			A        [2]int          `json:"a,omitzero"`
			St       struct{ X int } `json:"st,omitzero"`
			AnyNil   any             `json:"anynil,omitzero"`
		}{
			F:        1.5,
			EmptySl:  []int{},
			EmptyMap: map[string]int{},
			A:        [2]int{0, 1},
			St:       struct{ X int }{1},
			AnyNil:   (*int)(nil),
		}},
		{"both/empty_not_zero", struct {
			Sl []int `json:"sl,omitempty,omitzero"`
		}{Sl: []int{}}},
		{"both/zero_not_empty", struct {
			St struct{ X int } `json:"st,omitzero,omitempty"`
		}{}},
		{"both/neither", struct {
			Sl []int `json:"sl,omitempty,omitzero"`
		}{Sl: []int{1}}},
		{"string_option", struct {
			N int `json:"n,omitzero,string"`
			M int `json:"m,omitzero,string"`
		}{M: 7}},
		{"embedded_pointer/nil", zOuter{}},
		{"embedded_pointer/zero_fields", zOuter{zInner: &zInner{}}},
		{"embedded_pointer/set", zOuter{zInner: &zInner{A: 1, B: 2}, C: 3}},
		{"untagged_name", struct {
			Field int `json:",omitzero"`
		}{}},
		{"interface_typed_nil/omitempty", struct {
			A any `json:"a,omitempty"`
		}{A: (*int)(nil)}},
		{"interface_typed_nil/both", struct {
			A any `json:"a,omitempty,omitzero"`
			M any `json:"m,omitzero,omitempty"`
			N any `json:"n,omitempty,omitzero"`
		}{A: (*int)(nil), M: map[string]int(nil)}},
		{"mutating_IsZero/addressable", &zMutHolder{C: zMut{N: 1}}},
		{"mutating_IsZero/slice", []zMutHolder{{}, {C: zMut{N: 2}}}},
		{"addressability/slice_then_value", struct {
			B []zHolder `json:"b"`
			A zHolder   `json:"a"`
		}{B: []zHolder{{P: zPtr{N: -1}}}, A: zHolder{P: zPtr{N: -1}}}},
		{"addressability/value_then_slice", struct {
			A zHolder   `json:"a"`
			B []zHolder `json:"b"`
		}{A: zHolder{P: zPtr{N: -1}}, B: []zHolder{{P: zPtr{N: -1}}}}},
		{"unexported_embedded/non_struct", struct {
			zEmbInt `json:"x"`
		}{1}},
		{"unexported_embedded/IsZero_value", struct {
			zEmbValue `json:"v,omitzero"`
		}{zEmbValue{1}}},
		{"unexported_embedded/IsZero_pointer", struct {
			*zEmbPtr `json:"p,omitzero"`
		}{&zEmbPtr{1}}},
		{"unexported_embedded/IsZero_without_omitzero", struct {
			zEmbValue `json:"v"`
		}{zEmbValue{1}}},
		{"unexported_embedded/UnmarshalText", struct {
			zEmbUnmarshal `json:"u"`
		}{zEmbUnmarshal{1}}},
		{"unexported_embedded/ptr_MarshalJSON", struct {
			zEmbPtrJSON `json:"m"`
		}{zEmbPtrJSON{1}}},
		{"unexported_embedded/plain_omitzero", struct {
			zEmbPlain `json:"pl,omitzero"`
		}{zEmbPlain{1}}},
	}
}

// ansiRE matches the ANSI color sequences the Encoder emits.
var ansiRE = regexp.MustCompile("\x1b\\[[0-9;]*m")

// TestMarshal_OmitZeroMatchesStdlib verifies that the omitzero tag option
// behaves as in encoding/json: through Marshal, MarshalIndent, and a colored,
// indented Encoder, which use separate struct encoders.
func TestMarshal_OmitZeroMatchesStdlib(t *testing.T) {
	for _, tc := range omitZeroCases() {
		t.Run(tc.name, func(t *testing.T) {
			want, err := stdjson.Marshal(tc.v)
			require.NoError(t, err)
			got, err := jsoncolor.Marshal(tc.v)
			require.NoError(t, err)
			require.Equal(t, string(want), string(got), "Marshal")

			want, err = stdjson.MarshalIndent(tc.v, "", "  ")
			require.NoError(t, err)
			got, err = jsoncolor.MarshalIndent(tc.v, "", "  ")
			require.NoError(t, err)
			require.Equal(t, string(want), string(got), "MarshalIndent")

			var buf bytes.Buffer
			enc := jsoncolor.NewEncoder(&buf)
			enc.SetColors(jsoncolor.DefaultColors())
			enc.SetIndent("", "  ")
			require.NoError(t, enc.Encode(tc.v))
			require.Equal(t, string(want)+"\n", ansiRE.ReplaceAllString(buf.String(), ""), "colored Encoder")
		})
	}
}

// TestMarshal_OmitZeroMutatingIsZeroByValue verifies that a pointer-receiver
// IsZero that writes to its receiver is not called on the caller's memory
// when the field is not addressable. A struct literal passed by value can
// live in read-only memory, where such a write faults; encoding/json calls
// the method on a copy.
func TestMarshal_OmitZeroMutatingIsZeroByValue(t *testing.T) {
	want, err := stdjson.Marshal(zMutHolder{C: zMut{N: 1}})
	require.NoError(t, err)
	got, err := jsoncolor.Marshal(zMutHolder{C: zMut{N: 1}})
	require.NoError(t, err)
	require.Equal(t, string(want), string(got))

	got, err = jsoncolor.Marshal(zMutHolder{})
	require.NoError(t, err)
	require.Equal(t, "{}", string(got))

	// Copies of an interface share its data, so marshaling one value from
	// several goroutines must not write to it (checked under -race).
	var v any = zMutHolder{C: zMut{N: 3}}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			b, err := jsoncolor.Marshal(v)
			if err != nil || string(b) != `{"c":{"N":3}}` {
				t.Errorf("got %s, %v", b, err)
			}
		})
	}
	wg.Wait()
}

// TestMarshal_OmitZeroIsZeroInInterface verifies that a value held in an
// interface gets its own copy for a pointer-receiver IsZero even when the
// interface is in memory the encoder copied, such as a map value: that copy
// holds the interface, not the value it points to, which the method must
// not write.
func TestMarshal_OmitZeroIsZeroInInterface(t *testing.T) {
	for _, v := range []any{
		map[string]any{"k": zCountInner{}},
		map[string][]any{"k": {zCountInner{}}},
		map[string]struct{ A any }{"k": {zCountInner{}}},
	} {
		for range 2 {
			want, err := stdjson.Marshal(v)
			require.NoError(t, err)
			got, err := jsoncolor.Marshal(v)
			require.NoError(t, err)
			require.Equal(t, string(want), string(got))
		}
	}

	// Marshaling it from several goroutines must not write to it either
	// (checked under -race).
	m := map[string]any{"k": zMutHolder{C: zMut{N: 3}}}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			b, err := jsoncolor.Marshal(m)
			if err != nil || string(b) != `{"k":{"c":{"N":3}}}` {
				t.Errorf("got %s, %v", b, err)
			}
		})
	}
	wg.Wait()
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

// TestMarshal_OmitZeroIsZeroMemory verifies that a pointer-receiver IsZero
// runs on the memory that is then encoded, as in encoding/json: the field
// itself when it is addressable (including through an embedded pointer, even
// in a struct passed by value), otherwise a copy of the value, which is what
// gets encoded. Each case is built afresh for each encoder, since IsZero
// writes to it, and the caller's value is compared afterwards.
func TestMarshal_OmitZeroIsZeroMemory(t *testing.T) {
	cases := []struct {
		name string
		make func() (v any, after func() any)
	}{
		{"by_value", func() (any, func() any) {
			v := zCountInner{C: 1}
			return v, func() any { return v }
		}},
		{"addressable", func() (any, func() any) {
			v := &zCountInner{C: 1}
			return v, func() any { return *v }
		}},
		{"embedded_pointer_by_value", func() (any, func() any) {
			in := &zCountInner{C: 1}
			return zCountOuter{in}, func() any { return *in }
		}},
		{"map_value", func() (any, func() any) {
			m := map[string]zCountInner{"a": {C: 1}}
			return m, func() any { return m["a"] }
		}},
		{"slice_element", func() (any, func() any) {
			s := []zCountInner{{C: 1}}
			return s, func() any { return s[0] }
		}},
		{"both_tags_empty_value/by_value", func() (any, func() any) {
			v := zCountBoth{}
			return v, func() any { return v }
		}},
		{"both_tags_empty_value/addressable", func() (any, func() any) {
			v := &zCountBoth{}
			return v, func() any { return *v }
		}},
		{"array_by_value", func() (any, func() any) {
			a := [2]zCountInner{{C: 1}, {C: 5}}
			return a, func() any { return a }
		}},
		{"nested_by_value", func() (any, func() any) {
			v := zCountNested{A: zCountInner{C: 1}, B: zCountInner{C: 3}}
			return v, func() any { return v }
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, after := tc.make()
			want, err := stdjson.Marshal(v)
			require.NoError(t, err)
			wantAfter := after()

			v, after = tc.make()
			got, err := jsoncolor.Marshal(v)
			require.NoError(t, err)
			require.Equal(t, string(want), string(got))
			require.Equal(t, wantAfter, after(), "caller's value after encoding")
		})
	}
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
