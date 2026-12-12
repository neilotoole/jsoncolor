package jsoncolor_test

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neilotoole/jsoncolor"
	"github.com/stretchr/testify/require"
)

// These omitzero tests check jsoncolor on its own, not against
// encoding/json, so they also run with GOEXPERIMENT=nojsonv2, where
// jsoncolor keeps Go 1.27's default behavior (#98). The comparison tests
// are in tags_jsonv2_test.go.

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

// TestUnmarshal_EmbedFallbackRawNotObject verifies that decoding into a
// RawMessage catch-all field whose content does not end with a closing
// brace fails, rather than panicking as Go 1.27.5's encoding/json does.
func TestUnmarshal_EmbedFallbackRawNotObject(t *testing.T) {
	type R struct {
		R jsoncolor.RawMessage `json:",embed"`
	}
	for _, raw := range []string{`[1]`, ` `, `{"z":0`} {
		v := R{jsoncolor.RawMessage(raw)}
		err := jsoncolor.Unmarshal([]byte(`{"a":1}`), &v)
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, err, &te, "%q", raw)
	}
}

// TestUnmarshal_EmbedFallbackUnexportedNilPointer verifies that a member
// for a catch-all field promoted through a nil pointer to an unexported
// embedded struct fails, as any field there does, rather than panicking as
// Go 1.27.5's encoding/json does: with an *UnmarshalTypeError, after which
// the rest of the object is decoded (#129).
func TestUnmarshal_EmbedFallbackUnexportedNilPointer(t *testing.T) {
	type inner struct {
		M map[string]int `json:",embed"`
	}
	type outer struct {
		X int
		*inner
	}
	var v outer
	err := jsoncolor.Unmarshal([]byte(`{"k":2,"X":1}`), &v)
	require.ErrorContains(t, err, "cannot set embedded pointer to unexported struct")
	var te *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, err, &te)
	require.Equal(t, 1, v.X)
	require.Nil(t, v.inner)
}

// TestUnmarshal_EmbedFallbackRawLinear verifies that decoding many members
// into a RawMessage catch-all allocates in proportion to the input, not to
// the square of the number of members, as it did when each member copied
// the members before it.
func TestUnmarshal_EmbedFallbackRawLinear(t *testing.T) {
	type R struct {
		R jsoncolor.RawMessage `json:",embed"`
	}
	in := []byte{'{'}
	for i := range 8000 {
		if i > 0 {
			in = append(in, ',')
		}
		in = strconv.AppendQuote(in, fmt.Sprintf("k%06d", i))
		in = append(in, ':', '1')
	}
	in = append(in, '}')

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	var v R
	require.NoError(t, jsoncolor.Unmarshal(in, &v))
	runtime.ReadMemStats(&after)
	require.Equal(t, string(in), string(v.R))
	require.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(20*len(in)))
}

// TestMarshal_EmbedFallbackMapAllocs checks that encoding a map catch-all
// field allocates no more per member than encoding the map on its own.
func TestMarshal_EmbedFallbackMapAllocs(t *testing.T) {
	type E struct{ N int }
	type R struct {
		M map[string]E `json:",embed"`
	}
	const n = 1000
	r := R{M: make(map[string]E, n)}
	for i := range n {
		r.M["k"+strconv.Itoa(i)] = E{N: i}
	}
	allocs := func(v any) float64 {
		return testing.AllocsPerRun(10, func() {
			if _, err := jsoncolor.Marshal(v); err != nil {
				t.Fatal(err)
			}
		})
	}
	require.LessOrEqual(t, allocs(r), allocs(r.M)+5)
}

// TestFormatOptionFails checks, whatever the jsonv2 experiment setting,
// that a struct with a field tagged with json/v2's format option fails to
// encode and to decode from an object, as in Go 1.27's encoding/json by
// default (#104), and that null still decodes.
func TestFormatOptionFails(t *testing.T) {
	type inner struct {
		Y int `json:"y,omitempty,format:RFC3339"`
	}
	type outer struct {
		X int
		inner
	}
	const msg = "Go struct field Y has unsupported `format` tag option"

	b, err := jsoncolor.Marshal(outer{})
	require.Nil(t, b)
	var uve *jsoncolor.UnsupportedValueError
	require.ErrorAs(t, err, &uve)
	require.Equal(t, msg, uve.Str)
	require.EqualError(t, err, "json: unsupported value: "+msg)

	var buf bytes.Buffer
	enc := jsoncolor.NewEncoder(&buf)
	enc.SetColors(jsoncolor.DefaultColors())
	enc.SetIndent("", "  ")
	require.ErrorAs(t, enc.Encode([]any{1, outer{}}), &uve)
	require.Empty(t, buf.String())

	var v outer
	err = jsoncolor.Unmarshal([]byte(`{"X":1}`), &v)
	var ute *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, err, &ute)
	require.Equal(t, "object", ute.Value)
	require.Equal(t, reflect.TypeFor[inner](), ute.Type)
	require.EqualError(t, err, "json: cannot unmarshal object into Go value of type jsoncolor_test.inner: "+msg)
	require.Equal(t, outer{}, v)

	// The decoder skips the object, so the next value is read.
	dec := jsoncolor.NewDecoder(bytes.NewReader([]byte(`{"X":{"a":[1]}} 7`)))
	require.ErrorAs(t, dec.Decode(&v), &ute)
	var n int
	require.NoError(t, dec.Decode(&n))
	require.Equal(t, 7, n)

	p := &outer{}
	require.NoError(t, jsoncolor.Unmarshal([]byte(`null`), &p))
	require.Nil(t, p)

	// An empty format, or one on a field with embed and no name, is
	// discarded.
	type discarded struct {
		A int `json:"a,format:"`
		B int `json:",format:x,embed"`
	}
	b, err = jsoncolor.Marshal(discarded{A: 1, B: 2})
	require.NoError(t, err)
	require.Equal(t, `{"a":1,"B":2}`, string(b))
}

// TestDecoder_DontMatchCaseInsensitiveOverridesCaseIgnore verifies that
// DontMatchCaseInsensitiveStructFields keeps its documented contract, exact
// matches only, also for a field tagged case:ignore, which otherwise
// matches a member's name in another case.
func TestDecoder_DontMatchCaseInsensitiveOverridesCaseIgnore(t *testing.T) {
	type T struct {
		A int `json:"a,case:ignore"`
		B int `json:"b"`
	}
	const in = `{"A":1,"B":2}`

	var got T
	dec := jsoncolor.NewDecoder(strings.NewReader(in))
	dec.DontMatchCaseInsensitiveStructFields()
	require.NoError(t, dec.Decode(&got))
	require.Equal(t, T{}, got)

	dec = jsoncolor.NewDecoder(strings.NewReader(in))
	dec.DontMatchCaseInsensitiveStructFields()
	dec.DisallowUnknownFields()
	require.EqualError(t, dec.Decode(&got), `json: unknown field "A"`)

	got = T{}
	require.NoError(t, jsoncolor.Unmarshal([]byte(in), &got))
	require.Equal(t, T{A: 1, B: 2}, got)
}

// TestUnmarshal_StringOption pins how a struct field with the string
// option decodes, as Go 1.27's encoding/json does (#90), in both
// experiment modes. TestUnmarshal_StringOptionMatchesStdlib compares many
// more inputs with encoding/json directly, under the jsonv2 experiment.
func TestUnmarshal_StringOption(t *testing.T) {
	type T struct {
		I int     `json:",string"`
		U uint8   `json:",string"`
		F float64 `json:",string"`
		B bool    `json:",string"`
		S string  `json:",string"`
		P *int    `json:",string"`
	}

	// Numbers are parsed in Go's syntax; a quoted string is a JSON string.
	var v T
	require.NoError(t, jsoncolor.Unmarshal([]byte(`{"I":"+012","U":"255","F":"NaN","B":"false","S":"\"a\\u00e9\"","P":"-3"}`), &v))
	require.Equal(t, 12, v.I)
	require.Equal(t, uint8(255), v.U)
	require.True(t, v.F != v.F, "NaN")
	require.False(t, v.B)
	require.Equal(t, "a\u00e9", v.S)
	require.Equal(t, -3, *v.P)

	// null, bare or quoted, leaves a value as it is; a pointer is set to
	// nil by either.
	n := 5
	v = T{I: 1, U: 2, F: 3, B: true, S: "s", P: &n}
	require.NoError(t, jsoncolor.Unmarshal([]byte(`{"I":null,"U":"null","F":"null","B":"null","S":"null","P":"null"}`), &v))
	require.Equal(t, T{I: 1, U: 2, F: 3, B: true, S: "s"}, v)
	v.P = &n
	require.NoError(t, jsoncolor.Unmarshal([]byte(`{"P":null}`), &v))
	require.Nil(t, v.P)

	for _, tc := range []struct {
		in, value string
		syntax    bool // wraps strconv.ErrSyntax
		syntaxErr bool // wraps a *SyntaxError
	}{
		// A value that isn't a JSON string is named by its kind.
		{`{"I":12}`, "number", false, false},
		{`{"I":true}`, "bool", false, false},
		{`{"I":{}}`, "object", false, false},
		{`{"S":[1]}`, "array", false, false},
		// A number that doesn't parse is named with the string's content.
		{`{"I":"abc"}`, "number abc", false, false},
		{`{"I":" 1"}`, "number  1", false, false},
		{`{"I":"1.5"}`, "number 1.5", false, false},
		{`{"U":"256"}`, "number 256", false, false},
		{`{"F":"1e400"}`, "number 1e400", false, false},
		{`{"I":"\"1\""}`, `number "1"`, false, false},
		// A bool that isn't "true" or "false" is named with the string.
		{`{"B":"1"}`, `string "1"`, true, false},
		{`{"B":"TRUE"}`, `string "TRUE"`, true, false},
		// A string that isn't one JSON string wraps the syntax error.
		{`{"S":"abc"}`, "string", false, true},
		{`{"S":"\"a\"b"}`, "string", false, true},
		{`{"S":"\"\\ud800\""}`, "string", false, true},
		{`{"S":""}`, "string", false, true},
	} {
		v := T{I: 1, U: 2, F: 3, B: true, S: "s"}
		err := jsoncolor.Unmarshal([]byte(tc.in), &v)
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, err, &te, tc.in)
		require.Equal(t, tc.value, te.Value, tc.in)
		require.Equal(t, tc.syntax, errors.Is(err, strconv.ErrSyntax), tc.in)
		var se *jsoncolor.SyntaxError
		require.Equal(t, tc.syntaxErr, errors.As(err, &se), tc.in)
		require.Equal(t, T{I: 1, U: 2, F: 3, B: true, S: "s"}, v, tc.in)
	}
}

// TestUnmarshal_StringOptionStringAllocs checks that a string field with
// the string option doesn't copy what it decodes: it allocates no more
// than a field without the option decoding the same JSON string, plus the
// buffer for unescaping its content, if that has escapes.
func TestUnmarshal_StringOptionStringAllocs(t *testing.T) {
	type (
		withOption struct {
			X string `json:",string"`
		}
		without struct {
			X string
		}
	)
	for _, tc := range []struct {
		in    string
		extra float64
	}{
		{`{"X":"\"hello, this is a decoded string\""}`, 0},
		{`{"X":"\"hello, this is a decoded string\\n\""}`, 1},
	} {
		doc := []byte(tc.in)
		var w withOption
		var wo without
		got := testing.AllocsPerRun(100, func() { _ = jsoncolor.Unmarshal(doc, &w) })
		want := testing.AllocsPerRun(100, func() { _ = jsoncolor.Unmarshal(doc, &wo) })
		require.LessOrEqual(t, got, want+tc.extra, tc.in)
	}
}

// TestUnmarshal_NullPointerToPointer checks that null sets a pointer to
// nil, even a non-nil one to another pointer, as encoding/json does in
// both experiment modes. jsoncolor once set the innermost pointer to nil
// instead.
func TestUnmarshal_NullPointerToPointer(t *testing.T) {
	newPP := func() **int {
		i := 1
		p := &i
		return &p
	}

	t.Run("field", func(t *testing.T) {
		v := struct{ X **int }{X: newPP()}
		require.NoError(t, jsoncolor.Unmarshal([]byte(`{"X":null}`), &v))
		require.Nil(t, v.X)
	})
	t.Run("field-set-then-null", func(t *testing.T) {
		var v struct{ X **int }
		require.NoError(t, jsoncolor.Unmarshal([]byte(`{"X":0,"X":null}`), &v))
		require.Nil(t, v.X)
	})
	t.Run("field-three-levels", func(t *testing.T) {
		pp := newPP()
		v := struct{ X ***int }{X: &pp}
		require.NoError(t, jsoncolor.Unmarshal([]byte(`{"X":null}`), &v))
		require.Nil(t, v.X)
	})
	t.Run("top", func(t *testing.T) {
		pp := newPP()
		require.NoError(t, jsoncolor.Unmarshal([]byte(`null`), &pp))
		require.Nil(t, pp)
	})
	t.Run("slice-element", func(t *testing.T) {
		v := []**int{newPP()}
		require.NoError(t, jsoncolor.Unmarshal([]byte(`[null]`), &v))
		require.Equal(t, []**int{nil}, v)
	})
	t.Run("interface", func(t *testing.T) {
		// An interface holding a non-nil pointer is decoded through it,
		// so the pointer it points to is set to nil.
		pp := newPP()
		ppp := &pp
		v := struct{ X any }{X: ppp}
		require.NoError(t, jsoncolor.Unmarshal([]byte(`{"X":null}`), &v))
		require.Same(t, ppp, v.X)
		require.Nil(t, *ppp)
	})
}

// TestUnmarshal_NullUnsupportedType checks that null leaves a channel, a
// function or a complex number as it is, as in encoding/json, where any
// other value is an *UnmarshalTypeError.
func TestUnmarshal_NullUnsupportedType(t *testing.T) {
	ch := make(chan int)
	fn := func() {}
	v := struct {
		A chan int
		B func()
		C complex128
		D int
	}{A: ch, B: fn, C: 1i}
	require.NoError(t, jsoncolor.Unmarshal([]byte(`{"A":null,"B":null,"C":null,"D":1}`), &v))
	require.Equal(t, ch, v.A)
	require.NotNil(t, v.B)
	require.Equal(t, 1i, v.C)
	require.Equal(t, 1, v.D)

	var c chan int
	require.NoError(t, jsoncolor.Unmarshal([]byte(`null`), &c))
	require.Nil(t, c)

	var fs []func()
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[null]`), &fs))
	require.Len(t, fs, 1)

	var a [1]chan int
	require.NoError(t, jsoncolor.Unmarshal([]byte(`[null]`), &a))

	var ute *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, jsoncolor.Unmarshal([]byte(`{"A":1}`), &v), &ute)
}

// The times encoding/json fails to encode, as time.Time's MarshalJSON
// does, and the error it reports for each.
var unencodableTimes = []struct {
	name string
	t    time.Time
	err  string
}{
	{"year-10000", time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC), "year outside of range [0,9999]"},
	{"year-minus-1", time.Date(-1, 1, 1, 0, 0, 0, 0, time.UTC), "year outside of range [0,9999]"},
	{"zone-plus-25h", time.Date(2000, 1, 1, 0, 0, 0, 0, time.FixedZone("", 25*3600)), "timezone hour outside of range [0,23]"},
	{"zone-minus-24h", time.Date(2000, 1, 1, 0, 0, 0, 0, time.FixedZone("", -24*3600)), "timezone hour outside of range [0,23]"},
}

// TestMarshal_TimeOutOfRange checks that a time.Time that time.Time's
// MarshalJSON can't encode fails to encode, with and without colors, as a
// value and as a map key, with encoding/json's error (#108). It used to
// be written anyway.
func TestMarshal_TimeOutOfRange(t *testing.T) {
	for _, tc := range unencodableTimes {
		tt := tc.t
		for name, v := range map[string]any{
			"value":       tt,
			"pointer":     &tt,
			"field":       struct{ T time.Time }{tt},
			"any":         []any{tt},
			"map-key":     map[time.Time]int{tt: 1},
			"pointer-key": map[*time.Time]int{&tt: 1},
			"any-key":     map[any]int{tt: 1},
		} {
			for _, clrs := range []*jsoncolor.Colors{nil, jsoncolor.DefaultColors()} {
				msg := tc.name + "/" + name + ", colors " + strconv.FormatBool(clrs != nil)
				enc := jsoncolor.NewEncoder(new(discard))
				enc.SetColors(clrs)
				err := enc.Encode(v)
				var me *jsoncolor.MarshalerError
				require.ErrorAs(t, err, &me, msg)
				require.Equal(t, reflect.TypeFor[*time.Time](), me.Type, msg)
				require.EqualError(t, me.Err, tc.err, msg)
				require.EqualError(t, err, "json: error calling MarshalJSON for type *time.Time: "+tc.err, msg)
			}
		}
	}
}

// timePtr is a defined pointer to a time.Time, which has no methods.
type timePtr *time.Time

// TestMarshal_TimeDefinedPointerKey checks that a map key of a defined
// pointer type to time.Time, which has no methods, isn't named "" when
// nil, as a *time.Time key is: it fails as in encoding/json.
func TestMarshal_TimeDefinedPointerKey(t *testing.T) {
	_, err := jsoncolor.Marshal(map[timePtr]int{nil: 1})
	var uve *jsoncolor.UnsupportedValueError
	require.ErrorAs(t, err, &uve)

	tt := time.Date(2000, 1, 2, 3, 4, 5, 0, time.UTC)
	b, err := jsoncolor.Marshal(map[timePtr]int{&tt: 1})
	require.NoError(t, err)
	require.Equal(t, `{"2000-01-02T03:04:05Z":1}`, string(b))

	b, err = jsoncolor.Marshal(map[*time.Time]int{nil: 1})
	require.NoError(t, err)
	require.Equal(t, `{"":1}`, string(b))
}

// TestMarshal_TimeColored checks that a time.Time is still colored with
// Colors.Time.
func TestMarshal_TimeColored(t *testing.T) {
	clrs := &jsoncolor.Colors{Time: jsoncolor.Color("\x1b[35m")}
	b, err := jsoncolor.Marshal(time.Date(2000, 1, 2, 3, 4, 5, 6, time.UTC))
	require.NoError(t, err)
	require.Equal(t, `"2000-01-02T03:04:05.000000006Z"`, string(b))

	w := new(recorder)
	enc := jsoncolor.NewEncoder(w)
	enc.SetColors(clrs)
	require.NoError(t, enc.Encode(time.Date(2000, 1, 2, 3, 4, 5, 6, time.FixedZone("", 3600))))
	require.Equal(t, "\x1b[35m\"2000-01-02T03:04:05.000000006+01:00\"\x1b[0m\n", string(w.b))
}

// TestUnmarshal_TimeErrors checks that a time.Time is decoded from its
// unescaped string with time.Time's UnmarshalText, as encoding/json does,
// so that an invalid time fails with the time package's *time.ParseError,
// and the target keeps its value (#108). jsoncolor used to parse the
// string as it was in the input, and return an *UnmarshalTypeError.
func TestUnmarshal_TimeErrors(t *testing.T) {
	keep := time.Unix(5, 0).UTC()
	for _, tc := range []struct {
		in    string
		value string // the ParseError's Value
	}{
		{`"bad"`, "bad"},
		{`""`, ""},
		{`"2000-01-02T03:04"`, "2000-01-02T03:04"},
		{`"2000-01-02T03:04:05Z\""`, `2000-01-02T03:04:05Z"`},
		{"\"\x5cu0032000-01-02T03:04:05\"", "2000-01-02T03:04:05"},
		{`"2000-01-02t03:04:05z"`, "2000-01-02t03:04:05z"},
	} {
		got := keep
		err := jsoncolor.Unmarshal([]byte(tc.in), &got)
		var pe *time.ParseError
		require.ErrorAs(t, err, &pe, tc.in)
		require.Equal(t, tc.value, pe.Value, tc.in)
		require.Equal(t, time.RFC3339, pe.Layout, tc.in)
		require.Equal(t, keep, got, tc.in)

		var s struct{ T, U time.Time }
		err = jsoncolor.Unmarshal([]byte(`{"U":`+tc.in+`}`), &s)
		require.ErrorAs(t, err, &pe, tc.in)
	}

	// An escaped string is unescaped first.
	var got time.Time
	require.NoError(t, jsoncolor.Unmarshal([]byte("\"\x5cu0032000-01-02T03:04:05\x5cu005a\""), &got))
	require.Equal(t, time.Date(2000, 1, 2, 3, 4, 5, 0, time.UTC), got)

	// A value that isn't a string is still a type error.
	for _, in := range []string{`1`, `true`, `{}`, `[]`} {
		err := jsoncolor.Unmarshal([]byte(in), &got)
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, err, &te, in)
		require.Equal(t, reflect.TypeFor[time.Time](), te.Type, in)
	}
}

// TestUnmarshal_Duration checks that a time.Duration decodes as an int64,
// as encoding/json does: a JSON string, or a number that isn't an int64,
// fails with an *UnmarshalTypeError naming time.Duration, and leaves the
// target as it was (#108). jsoncolor used to parse a string with
// time.ParseDuration, and name int32 in the error for a number.
func TestUnmarshal_Duration(t *testing.T) {
	for _, in := range []string{
		`"1s"`, `"1000"`, `""`, "\"\x5cu0031s\"", `1.5`, `1e3`, `-1e3`, `9223372036854775808`,
		`-9223372036854775809`, `true`, `{}`, `[]`,
	} {
		got := time.Duration(5)
		err := jsoncolor.Unmarshal([]byte(in), &got)
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, err, &te, in)
		require.Equal(t, reflect.TypeFor[time.Duration](), te.Type, in)
		require.Equal(t, time.Duration(5), got, in)
	}

	for in, want := range map[string]time.Duration{
		`1500`:                 1500,
		`-5`:                   -5,
		`0`:                    0,
		`-9223372036854775808`: -1 << 63,
		`9223372036854775807`:  1<<63 - 1,
	} {
		var got time.Duration
		require.NoError(t, jsoncolor.Unmarshal([]byte(in), &got), in)
		require.Equal(t, want, got, in)
	}

	// A malformed number is a syntax error, not a type error.
	for _, in := range []string{`123e`, `123.`, `1.e5`, `-`, `-1e`} {
		got := time.Duration(5)
		err := jsoncolor.Unmarshal([]byte(in), &got)
		var se *jsoncolor.SyntaxError
		require.ErrorAs(t, err, &se, in)
		require.Equal(t, time.Duration(5), got, in)
	}

	// Parse returns the input after a value that fails, so a caller can
	// go on from there.
	for _, in := range []string{
		`9223372036854775808 42`, `-9223372036854775809 42`, `1.5 42`, `1e3 42`, `"1s" 42`, `true 42`,
	} {
		var got time.Duration
		rest, err := jsoncolor.Parse([]byte(in), &got, 0)
		var te *jsoncolor.UnmarshalTypeError
		require.ErrorAs(t, err, &te, in)
		require.Equal(t, reflect.TypeFor[time.Duration](), te.Type, in)
		require.Equal(t, "42", string(rest), in)
	}

	// The string option quotes the number, as for an int64.
	var s struct {
		D time.Duration `json:",string"`
		P *time.Duration
	}
	require.NoError(t, jsoncolor.Unmarshal([]byte(`{"D":"1000","P":2000}`), &s))
	require.Equal(t, time.Duration(1000), s.D)
	require.Equal(t, time.Duration(2000), *s.P)

	err := jsoncolor.Unmarshal([]byte(`{"P":"1s"}`), &s)
	var te *jsoncolor.UnmarshalTypeError
	require.ErrorAs(t, err, &te)
	require.Equal(t, reflect.TypeFor[time.Duration](), te.Type)
}

// discard is an io.Writer that discards what it's given.
type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

// recorder is an io.Writer that keeps what it's given.
type recorder struct{ b []byte }

func (r *recorder) Write(p []byte) (int, error) {
	r.b = append(r.b, p...)
	return len(p), nil
}
