//go:build goexperiment.jsonv2

package jsoncolor_test

import (
	"bytes"
	stdjson "encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"math/rand/v2"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neilotoole/jsoncolor"
	"github.com/stretchr/testify/require"
)

// These tests compare which struct fields jsoncolor encodes and decodes,
// among fields promoted from embedded structs, with encoding/json.

// Types that embed a struct whose fields lead back to them (#97), or embed
// themselves. Those embedded by pointer are exported, so that decoding can
// allocate them.
type (
	eB struct {
		X int
		P *EA
	}
	EA struct{ eB }

	eMapB struct {
		X int
		M map[string]eMapA
	}
	eMapA struct{ eMapB }

	eSliceB struct {
		X int
		S []eSliceA
	}
	eSliceA struct{ eSliceB }

	ESelf struct {
		X int
		*ESelf
	}

	ECycA struct {
		X int
		*ECycB
	}
	ECycB struct {
		Y int
		*ECycA
	}

	// EDeepA has Z at depth 1 (eDeepC) and at depth 3 (through EDeepB and
	// EDeepA itself): the less deep field is used.
	EDeepA struct {
		*EDeepB
		eDeepC
	}
	EDeepB struct {
		Y int
		*EDeepA
	}
	eDeepC struct{ Z int }

	// eHolder reaches ECycB both by embedding and through a field.
	eHolder struct {
		ECycA
		Bs []ECycB
	}

	eDupTags struct {
		A int `json:"x"`
		B int `json:"x"` //nolint:govet // deliberately the same name
	}
	eDupOneTag struct {
		X int
		B int `json:"X"` //nolint:govet // deliberately the same name
	}
	// eInvalidTag's X has a name that encoding/json and jsoncolor reject, so
	// it is named X as if untagged, and Y's tag dominates it.
	eInvalidTag struct {
		X int `json:"'x,omitempty"`
		Y int `json:"X"`
	}
	eDupEmbedded struct {
		eDupTags
		Y int `json:"x2"`
	}

	// A struct embedded more than once contributes its own fields each
	// time, at their depth, but the structs it embeds only the first time:
	// eShared, reached twice at depth 2 (and again at depth 3 through
	// eDetour), promotes eLeaf's X once, from eLeft, as in encoding/json.
	eLeaf   struct{ X int }
	eShared struct {
		eLeaf
		S int
	}
	eLeft   struct{ eShared }
	eDetour struct{ eShared }
	eRight  struct {
		eShared
		eDetour
	}
	eRoot struct {
		eLeft
		eRight
	}
	eDiamondRight struct{ eShared }
	eDiamond      struct {
		eLeft
		eDiamondRight
	}

	// EDense* embed each other, by pointer, all ways round.
	EDense0 struct {
		X0 int
		*EDense1
		*EDense2
		*EDense3
	}
	EDense1 struct {
		X1 int
		*EDense0
		*EDense2
		*EDense3
	}
	EDense2 struct {
		X2 int
		*EDense0
		*EDense1
		*EDense3
	}
	EDense3 struct {
		X3 int
		*EDense0
		*EDense1
		*EDense2
	}

	// json/v2's embed option inlines a named struct field without a name,
	// as if it were embedded (#103).
	eOptIn    struct{ A, B int }
	eOptValue struct {
		N eOptIn `json:",embed"`
	}
	eOptPtr struct {
		N *eOptIn `json:",embed"`
	}
	eOptOuter struct {
		A int
		N eOptIn `json:",embed"`
	}
	eOptOptions struct {
		N *eOptIn `json:",omitempty,string,embed"`
	}
	eOptNamed struct {
		N eOptIn `json:"n,embed"`
	}
	eOptNested struct {
		X int
		N eOptValue `json:",embed"`
	}
	eOptAndAnon struct {
		eOptIn
		N eOptIn `json:",embed"`
	}
	EOptSelf struct {
		X int
		N *EOptSelf `json:",embed"`
	}
	eOptNamedPtr  *eOptIn
	eOptNamedPtrs struct {
		P eOptNamedPtr `json:",embed"`
	}
	eOptMarshaler   struct{ V int }
	eOptOfMarshaler struct {
		M eOptMarshaler `json:",embed"`
	}
)

func (eOptMarshaler) MarshalJSON() ([]byte, error) { return []byte(`"m"`), nil }

// TestMarshal_EmbeddedFieldsMatchStdlib verifies that the fields promoted
// from embedded structs, including ones whose types refer back to the
// embedding struct, are those encoding/json encodes and decodes.
func TestMarshal_EmbeddedFieldsMatchStdlib(t *testing.T) {
	cyc := &ECycA{X: 1, ECycB: &ECycB{Y: 2, ECycA: &ECycA{X: 3}}}
	for _, v := range []any{
		&eB{X: 1, P: &EA{eB{X: 2}}},
		eB{X: 1, P: &EA{eB{X: 2}}},
		EA{eB{X: 1, P: &EA{eB{X: 2}}}},
		eMapB{X: 1, M: map[string]eMapA{"k": {eMapB{X: 2}}}},
		&eMapB{X: 1, M: map[string]eMapA{"k": {eMapB{X: 2}}}},
		eSliceB{X: 1, S: []eSliceA{{eSliceB{X: 2}}}},
		&eSliceB{X: 1, S: []eSliceA{{eSliceB{X: 2}}}},
		ESelf{X: 1, ESelf: &ESelf{X: 2}},
		cyc, *cyc, cyc.ECycB, *cyc.ECycB,
		EDeepA{&EDeepB{Y: 1}, eDeepC{2}},
		EDeepB{Y: 1, EDeepA: &EDeepA{eDeepC: eDeepC{3}}},
		eHolder{ECycA{X: 1, ECycB: &ECycB{Y: 2}}, []ECycB{{Y: 3, ECycA: &ECycA{X: 4}}}},
		&eHolder{ECycA{X: 1, ECycB: &ECycB{Y: 2}}, []ECycB{{Y: 3, ECycA: &ECycA{X: 4}}}},
		eDupTags{1, 2}, eDupOneTag{1, 2}, eDupEmbedded{eDupTags{1, 2}, 3},
		eInvalidTag{Y: 2}, eInvalidTag{X: 1, Y: 2},
		eRoot{eLeft{eShared{eLeaf{1}, 2}}, eRight{eShared{eLeaf{3}, 4}, eDetour{eShared{eLeaf{5}, 6}}}},
		eDiamond{eLeft{eShared{eLeaf{1}, 2}}, eDiamondRight{eShared{eLeaf{3}, 4}}},
		eLeft{eShared{eLeaf{1}, 2}},
		eOptValue{eOptIn{1, 2}}, eOptPtr{&eOptIn{1, 2}}, eOptPtr{}, &eOptPtr{},
		eOptOuter{9, eOptIn{1, 2}}, eOptOptions{}, eOptOptions{&eOptIn{1, 2}},
		eOptNamed{eOptIn{1, 2}}, eOptNested{1, eOptValue{eOptIn{2, 3}}},
		eOptAndAnon{eOptIn{1, 2}, eOptIn{3, 4}}, EOptSelf{1, &EOptSelf{2, nil}},
		eOptNamedPtrs{&eOptIn{1, 2}}, eOptOfMarshaler{eOptMarshaler{3}},
		&EDense0{X0: 1, EDense1: &EDense1{X1: 2, EDense2: &EDense2{X2: 3}}, EDense3: &EDense3{X3: 4}},
		EDense2{X2: 1, EDense3: &EDense3{X3: 2, EDense0: &EDense0{X0: 3}}},
	} {
		t.Run(fmt.Sprintf("%T", v), func(t *testing.T) {
			requireFieldsMatchStdlib(t, v)
		})
	}
}

// requireFieldsMatchStdlib checks that jsoncolor encodes v as encoding/json
// does, and decodes that output, and an object naming every field, into the
// same fields of a new value of v's type.
func requireFieldsMatchStdlib(t *testing.T, v any) {
	t.Helper()
	want, err := stdjson.Marshal(v)
	require.NoError(t, err)
	got, err := jsoncolor.Marshal(v)
	require.NoError(t, err)
	require.Equal(t, string(want), string(got))

	typ := reflect.TypeOf(v)
	if typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	for _, in := range [][]byte{want, allFieldNamesJSON(typ)} {
		wantV, gotV := reflect.New(typ), reflect.New(typ)
		wantErr := stdjson.Unmarshal(in, wantV.Interface())
		gotErr := jsoncolor.Unmarshal(in, gotV.Interface())
		require.Equal(t, wantErr == nil, gotErr == nil, "decoding %s: %v, encoding/json: %v", in, gotErr, wantErr)
		require.Equal(t, wantV.Elem().Interface(), gotV.Elem().Interface(), "decoding %s", in)
	}
}

// allFieldNamesJSON returns an object with a distinct number for each name
// and tag of an int field of t or the structs it embeds, so that decoding
// shows which field each name sets.
func allFieldNamesJSON(t reflect.Type) []byte {
	names := map[string]bool{}
	var walk func(reflect.Type, int)
	walk = func(t reflect.Type, depth int) {
		if depth > 4 {
			return
		}
		for i := range t.NumField() {
			f := t.Field(i)
			ft := f.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if f.Anonymous && ft.Kind() == reflect.Struct {
				walk(ft, depth+1)
			}
			if f.Type.Kind() != reflect.Int {
				continue
			}
			names[f.Name] = true
			if tag := f.Tag.Get("json"); tag != "" {
				names[tag] = true
			}
		}
	}
	walk(t, 0)
	names["unknown"] = true // for a catch-all field, if there is one
	b := []byte{'{'}
	n := 0
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if n > 0 {
			b = append(b, ',')
		}
		n++
		b = strconv.AppendQuote(b, name)
		b = append(b, ':')
		b = strconv.AppendInt(b, int64(100+n), 10)
	}
	return append(b, '}')
}

// TestMarshal_EmbeddedFieldsRandomMatchStdlib builds random struct types,
// whose int fields share a few names and tags at various depths of
// embedding, by value and by pointer, and checks that jsoncolor encodes and
// decodes the fields encoding/json does.
func TestMarshal_EmbeddedFieldsRandomMatchStdlib(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	names := []string{"A", "B", "C"}
	var next int
	// built holds struct types built so far, which are sometimes embedded
	// again, so that one type is reached more than once.
	type builtType struct {
		typ reflect.Type
		val reflect.Value
	}
	var built []builtType
	// build returns a random struct type and a value of it with distinct
	// numbers in its fields.
	var build func(depth int) (reflect.Type, reflect.Value)
	build = func(depth int) (reflect.Type, reflect.Value) {
		n := 1 + rng.IntN(4)
		fields := make([]reflect.StructField, 0, n)
		var subs []reflect.Value
		used := map[string]bool{}
		for i := range n {
			if depth < 3 && rng.IntN(3) == 0 {
				var st reflect.Type
				var sv reflect.Value
				if len(built) > 0 && rng.IntN(3) == 0 {
					b := built[rng.IntN(len(built))]
					st, sv = b.typ, b.val
				} else {
					st, sv = build(depth + 1)
				}
				name := "E" + strconv.Itoa(depth) + strconv.Itoa(i)
				f := reflect.StructField{Name: name, Type: st, Anonymous: true}
				if rng.IntN(4) == 0 {
					// A named field inlined by json/v2's embed option.
					f.Anonymous, f.Tag = false, `json:",embed"`
				}
				if rng.IntN(2) == 0 {
					f.Type = reflect.PointerTo(st)
					if rng.IntN(4) == 0 {
						sv = reflect.Zero(f.Type) // nil
					} else {
						p := reflect.New(st)
						p.Elem().Set(sv)
						sv = p
					}
				}
				fields = append(fields, f)
				subs = append(subs, sv)
				continue
			}
			if rng.IntN(8) == 0 {
				// A catch-all field (#103), holding a member that may
				// share a name with a field.
				f := reflect.StructField{
					Name: "M" + strconv.Itoa(depth) + strconv.Itoa(i),
					Type: reflect.TypeFor[map[string]int](),
					Tag:  `json:",embed"`,
				}
				next++
				fields = append(fields, f)
				subs = append(subs, reflect.ValueOf(map[string]int{names[rng.IntN(len(names))] + "m": next}))
				continue
			}
			name := names[rng.IntN(len(names))]
			if used[name] {
				name += strconv.Itoa(i) // Go field names must be unique
			}
			used[name] = true
			f := reflect.StructField{Name: name, Type: reflect.TypeFor[int]()}
			if rng.IntN(3) == 0 {
				f.Tag = reflect.StructTag(`json:"` + names[rng.IntN(len(names))] + `"`)
			}
			fields = append(fields, f)
			subs = append(subs, reflect.Value{})
		}
		st := reflect.StructOf(fields)
		sv := reflect.New(st).Elem()
		for i, sub := range subs {
			if sub.IsValid() {
				sv.Field(i).Set(sub)
			} else {
				next++
				sv.Field(i).SetInt(int64(next))
			}
		}
		built = append(built, builtType{st, sv})
		return st, sv
	}
	for i := range 3000 {
		if len(built) > 50 {
			built = built[:0]
		}
		_, v := build(0)
		ok := t.Run(strconv.Itoa(i), func(t *testing.T) {
			requireFieldsMatchStdlib(t, v.Interface())
			requireFieldsMatchStdlib(t, v.Addr().Interface())
		})
		if !ok {
			t.Logf("type: %v", v.Type())
			break
		}
	}
}

// Types with a catch-all field: a map or RawMessage tagged with json/v2's
// embed option and no name (#103).
type (
	fbKey    string
	fbMapAny map[string]any
	// FbHasMaps is exported, so that decoding can allocate it when it is
	// embedded by pointer.
	FbHasMaps struct {
		Y int
		M map[string]int `json:",embed"`
	}
	fbPtrMethod struct{ V int }
	fbValMethod struct{ V int }
)

func (*fbPtrMethod) MarshalJSON() ([]byte, error) { return []byte(`"ptr"`), nil }
func (fbValMethod) MarshalJSON() ([]byte, error)  { return []byte(`"val"`), nil }

// TestMarshal_EmbedFallbackMatchesStdlib verifies that a catch-all field's
// members are encoded as in encoding/json, compactly and indented: after
// the struct's other fields, map keys sorted, and a RawMessage's members
// compacted; and that only the least deep catch-all field is used.
func TestMarshal_EmbedFallbackMatchesStdlib(t *testing.T) {
	for i, v := range []any{
		struct {
			X int
			M map[string]any `json:",embed"`
			Z int
		}{1, map[string]any{"b": 2, "a": "<x>", "X": 9, "n": []int{1, 2}}, 3},
		struct {
			X int
			M map[string]int `json:",embed"`
		}{X: 1},
		struct {
			M map[string]int `json:",embed"`
		}{map[string]int{}},
		struct {
			M map[fbKey]int `json:",embed"`
		}{map[fbKey]int{"k": 1}},
		struct {
			M *map[string]int `json:",embed"`
		}{&map[string]int{"k": 1}},
		struct {
			X int
			M *map[string]int `json:",embed"`
		}{X: 1},
		struct {
			X int
			R stdjson.RawMessage `json:",embed"`
		}{1, stdjson.RawMessage(` { "b" : [ 1 , {"z":"<"} ] , "a":"<" } `)},
		struct {
			R stdjson.RawMessage `json:",embed"`
		}{stdjson.RawMessage("{\"\\u0061\":\"\\u0062<\"}")},
		struct {
			R stdjson.RawMessage `json:",embed"`
		}{},
		struct {
			X int
			R stdjson.RawMessage `json:",embed"`
		}{1, stdjson.RawMessage(`{}`)},
		struct {
			R stdjson.RawMessage `json:",embed"`
		}{stdjson.RawMessage(`{"a":1,"a":2}`)},
		struct {
			X int
			FbHasMaps
		}{1, FbHasMaps{2, map[string]int{"k": 3}}},
		struct {
			X int
			*FbHasMaps
		}{X: 1},
		struct {
			M map[string]int     `json:",embed"`
			R stdjson.RawMessage `json:",embed"`
		}{map[string]int{"k": 1}, stdjson.RawMessage(`{"r":2}`)},
		struct {
			M map[string]int `json:",embed"`
			FbHasMaps
		}{map[string]int{"k": 1}, FbHasMaps{2, map[string]int{"j": 3}}},
		struct {
			M map[stdjson.Number]int `json:",embed"`
		}{map[stdjson.Number]int{"1": 1}},
		struct {
			M map[int]int `json:",embed"`
		}{map[int]int{1: 1}},
		struct {
			X int
			fbMapAny
		}{1, fbMapAny{"k": 1}},
		struct {
			M map[string]int `json:",omitempty,embed"`
		}{map[string]int{"k": 1}},
		struct {
			M map[string]fbPtrMethod `json:",embed"`
		}{map[string]fbPtrMethod{"k": {1}}},
		struct {
			M map[string]fbValMethod `json:",embed"`
		}{map[string]fbValMethod{"k": {1}}},
		struct {
			M map[string]string `json:",embed"`
		}{map[string]string{"a\xff": "<"}},
	} {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			want, err := stdjson.Marshal(v)
			require.NoError(t, err)
			got, err := jsoncolor.Marshal(v)
			require.NoError(t, err)
			require.Equal(t, string(want), string(got))

			want, err = stdjson.MarshalIndent(v, ">", "  ")
			require.NoError(t, err)
			got, err = jsoncolor.MarshalIndent(v, ">", "  ")
			require.NoError(t, err)
			require.Equal(t, string(want), string(got))

			// Colored, the output is the same but for the colors, and
			// the catch-all's keys are colored like the others.
			colored, err := jsoncolor.Append(nil, v, jsoncolor.EscapeHTML|jsoncolor.SortMapKeys, jsoncolor.DefaultColors(), nil)
			require.NoError(t, err)
			want, _ = stdjson.Marshal(v)
			require.Equal(t, string(want), ansiRe.ReplaceAllString(string(colored), ""))
		})
	}
}

// TestMarshal_EmbedFallbackErrorsMatchStdlib verifies that a RawMessage
// catch-all that is not a JSON object fails as in encoding/json.
func TestMarshal_EmbedFallbackErrorsMatchStdlib(t *testing.T) {
	type R struct {
		X int
		R stdjson.RawMessage `json:",embed"`
	}
	for _, raw := range []string{`[1]`, `   `, `"s"`} {
		v := R{1, stdjson.RawMessage(raw)}
		_, want := stdjson.Marshal(v)
		_, got := jsoncolor.Marshal(v)
		require.Error(t, want)
		require.IsType(t, want, got)
		require.Equal(t, want.Error(), got.Error())
	}
	// Invalid JSON fails too, with the same message; see
	// TestMarshal_EmbedFallbackInvalidMatchesStdlib.
}

// TestUnmarshal_EmbedFallbackMatchesStdlib verifies that members that match
// no field are decoded into a catch-all field as in encoding/json.
func TestUnmarshal_EmbedFallbackMatchesStdlib(t *testing.T) {
	type (
		MS struct {
			X int
			M map[string]int `json:",embed"`
		}
		MA struct {
			M map[string]any `json:",embed"`
		}
		RS struct {
			X int
			R stdjson.RawMessage `json:",embed"`
		}
		PS struct {
			X int
			*FbHasMaps
		}
		NM struct {
			M *map[string]int `json:",embed"`
		}
	)
	for _, tc := range []struct {
		in string
		v  func() any
	}{
		{`{"X":1,"a":2,"b":3}`, func() any { return &MS{} }},
		{`{"a":2}`, func() any { return &MS{M: map[string]int{"z": 9}} }},
		{`{"x":5,"X2":1}`, func() any { return &MS{} }},
		{`{"a":{"q":1},"b":[1]}`, func() any { return &MA{} }},
		{`{"a":{"q":1}}`, func() any { return &MA{M: map[string]any{"a": map[string]any{"p": 0}}} }},
		{`{"X":1,"a": [ 1 ],"b":"<"}`, func() any { return &RS{} }},
		{`{"a":1}`, func() any { return &RS{R: stdjson.RawMessage(`{"z":0}`)} }},
		{`{"a":1}`, func() any { return &RS{R: stdjson.RawMessage(` { "z" : 0 } `)} }},
		{`{"a":1}`, func() any { return &RS{R: stdjson.RawMessage(`{}`)} }},
		{`{"a":1}`, func() any { return &RS{R: stdjson.RawMessage(`}`)} }},
		{`{"a":1}`, func() any { return &RS{R: stdjson.RawMessage(`[1,}`)} }},
		{"{\"\\u0061\":1}", func() any { return &RS{} }},
		{`{"X":1,"k":2}`, func() any { return &PS{} }},
		{`{"k":2}`, func() any { return &NM{} }},
	} {
		t.Run(tc.in, func(t *testing.T) {
			want, got := tc.v(), tc.v()
			require.NoError(t, stdjson.Unmarshal([]byte(tc.in), want))
			require.NoError(t, jsoncolor.Unmarshal([]byte(tc.in), got))
			require.Equal(t, want, got)
		})
	}

	// DisallowUnknownFields does not apply to members a catch-all takes.
	var want, got MS
	dec := stdjson.NewDecoder(strings.NewReader(`{"X":1,"a":2}`))
	dec.DisallowUnknownFields()
	require.NoError(t, dec.Decode(&want))
	jdec := jsoncolor.NewDecoder(strings.NewReader(`{"X":1,"a":2}`))
	jdec.DisallowUnknownFields()
	require.NoError(t, jdec.Decode(&got))
	require.Equal(t, want, got)
}

// TestMarshal_EmbedFallbackDepthMatchesStdlib verifies that a RawMessage
// catch-all may nest as deep as encoding/json allows: its own braces are
// not written, the struct's taking their place, so its members may be
// nested to the limit counted from the struct.
func TestMarshal_EmbedFallbackDepthMatchesStdlib(t *testing.T) {
	type R struct {
		R stdjson.RawMessage `json:",embed"`
	}
	for _, n := range []int{9997, 9998, 9999, 10000} {
		raw := `{"a":` + strings.Repeat("[", n) + "0" + strings.Repeat("]", n) + "}"
		for _, v := range []any{R{stdjson.RawMessage(raw)}, []any{R{stdjson.RawMessage(raw)}}} {
			want, wantErr := stdjson.Marshal(v)
			got, gotErr := jsoncolor.Marshal(v)
			require.Equal(t, fmt.Sprint(wantErr), fmt.Sprint(gotErr), "n=%d %T", n, v)
			require.Equal(t, string(want), string(got), "n=%d %T", n, v)
		}
	}
}

// TestMarshal_EmbedFallbackInvalidMatchesStdlib verifies that encoding a
// RawMessage catch-all field that holds invalid JSON, or isn't a JSON
// object, fails with the error encoding/json returns: for most invalid
// JSON, jsontext's message, with the pointer and offset within the field
// where it gives them, which can blame a different character than
// jsoncolor's scan (#141). It also verifies that members nested too deep
// only below the struct fail with encoding/json's *SyntaxError, at its
// offset in the output.
func TestMarshal_EmbedFallbackInvalidMatchesStdlib(t *testing.T) {
	type (
		R struct {
			R stdjson.RawMessage `json:",embed"`
		}
		XR struct {
			X int
			R stdjson.RawMessage `json:",embed"`
		}
		Outer struct {
			A []XR
			M map[string]R
		}
	)
	nest := func(n int) string { return strings.Repeat("[", n) + strings.Repeat("]", n) }
	raws := []string{
		`{"a":1} x`, `{"a":1,}`, `{"a":[1,}]}`, `{"a":{"b":[1 2]}}`, ` {"a":1`,
		`{"a" 1}`, `{"a":tru}`, `{"a":"\x"}`, `{"a":1}}`, `{"a":1}{`, `{,}`,
		`{"a":01}`, `{"a":1,"b"}`, `{"a":1 "b":2}`, "{\"a\":\"\t\"}",
		`{"a":"\ud800"}x`, `{"<":"<","a":[}`, `{"a":1,"b":[1,2,}`,
		// Too deep in the field itself, and only below the struct.
		`{"a":` + nest(10000) + `}`, `{"a":` + nest(9999) + `}`,
		`{"a":` + nest(9998) + `}`, `{"a":` + nest(9997) + `}`,
		`{"<":"<","b":` + nest(9998) + `}`, `{"b":` + nest(9998) + `,"a":x}`,
		`{"b":` + nest(9998) + `x}`,
		// Not an object, and an invalid first token.
		`[1]`, `   `, `"s"`, `[1,}`, `1 x`, ` x`, `x`, `}`, `"s`, `tru`, `-`,
		`"\x"`, "\"\t\"", "\x00", "\ufeff{}",
		// Valid.
		`{"a":1}`, "{\"a\":\"\xff\"}", `{"a":1,"a":2}`, `{}`, ` { } `,
	}
	for i, raw := range raws {
		r := stdjson.RawMessage(raw)
		for _, v := range []any{
			R{r},
			XR{1, r},
			[]any{XR{1, r}},
			Outer{A: []XR{{}, {2, r}}},
			Outer{M: map[string]R{"k": {r}}},
		} {
			for _, html := range []bool{true, false} {
				t.Run(fmt.Sprintf("%d/%T/html=%t", i, v, html), func(t *testing.T) {
					wantErr := stdjson.NewEncoder(io.Discard)
					wantErr.SetEscapeHTML(html)
					want := wantErr.Encode(v)
					for _, indent := range []string{"", "  "} {
						enc := jsoncolor.NewEncoder(io.Discard)
						enc.SetEscapeHTML(html)
						enc.SetIndent("", indent)
						got := enc.Encode(v)
						if want == nil {
							require.NoError(t, got)
							continue
						}
						require.Error(t, got)
						require.IsType(t, want, got)
						require.Equal(t, want.Error(), got.Error())
						var wantUE, gotUE *jsoncolor.UnsupportedValueError
						if errors.As(want, &wantUE) {
							require.ErrorAs(t, got, &gotUE)
							require.Equal(t, wantUE.Value.IsValid(), gotUE.Value.IsValid())
						}
						var wantSE, gotSE *jsoncolor.SyntaxError
						if errors.As(want, &wantSE) {
							require.ErrorAs(t, got, &gotSE)
							require.Equal(t, wantSE.Offset, gotSE.Offset)
						}
					}
				})
			}
		}
	}
}

// Go 1.27's encoding/json rejects json/v2's format option only with the
// jsonv2 experiment, which is the default; jsoncolor always does (#98).

type (
	fmtPlain struct {
		X int `json:"x,format:foo"`
	}
	fmtInner struct {
		A int
		Y int `json:",format:bar"`
	}
	fmtOuter struct {
		Z int
		fmtInner
	}
	fmtOuterPtr struct {
		X int
		*fmtInner
	}
	fmtOrder struct {
		fmtInner
		P int `json:",format:p"`
	}
	fmtConflict struct {
		A int `json:"n,format:x"`
		B int `json:"n"`
	}
	fmtEmbedOption struct {
		X int
		N fmtInner `json:",format:x,embed"`
	}
	fmtEmbedScalar struct {
		N int `json:",format:x,embed"`
	}
	fmtDash struct {
		N int `json:"-,format:x"`
	}
	fmtIgnored struct {
		N int `json:"-"`
		n int `json:",format:x"` //nolint:unused // never read: unexported
	}
	fmtEmpty struct {
		N int `json:"n,format:"`
	}
	fmtEmptyQuoted struct {
		N int `json:"n,format:''"`
	}
	fmtQuoted struct {
		N int `json:"n,format:'a,b',omitempty"`
	}
	fmtLast struct {
		N int `json:"n,omitempty,format:RFC3339"`
	}
	fmtUnexported struct {
		Q int `json:",format:q"`
	}
	fmtUnexportedEmbed struct {
		fmtUnexported
	}
	fmtMethods struct {
		X int `json:"x,format:foo"`
	}
	fmtPtrMethod struct {
		X int `json:"x,format:foo"`
	}
)

func (*fmtPtrMethod) MarshalJSON() ([]byte, error) { return []byte(`"pm"`), nil }

func (fmtMethods) MarshalJSON() ([]byte, error) { return []byte(`1`), nil }
func (*fmtMethods) UnmarshalJSON([]byte) error  { return nil }

// TestMarshal_FormatOptionMatchesStdlib checks that a struct with a field
// tagged with json/v2's format option, or that inlines one, fails to
// encode and to decode from an object as in encoding/json, and that one
// whose option encoding/json discards does not.
func TestMarshal_FormatOptionMatchesStdlib(t *testing.T) {
	for _, v := range []any{
		fmtPlain{X: 1}, fmtOuter{}, fmtOuterPtr{}, fmtOrder{}, fmtConflict{},
		fmtEmbedOption{}, fmtEmbedScalar{N: 1}, fmtDash{}, fmtIgnored{}, fmtEmpty{N: 1},
		fmtEmptyQuoted{N: 1}, fmtQuoted{N: 1}, fmtLast{N: 1}, fmtUnexportedEmbed{}, fmtMethods{},
	} {
		typ := reflect.TypeOf(v)
		t.Run(typ.Name(), func(t *testing.T) {
			want, wantErr := stdjson.Marshal(v)
			got, gotErr := jsoncolor.Marshal(v)
			requireSameError(t, wantErr, gotErr)
			require.Equal(t, string(want), string(got))

			var wantBuf, gotBuf bytes.Buffer
			requireSameError(t, stdjson.NewEncoder(&wantBuf).Encode(v), jsoncolor.NewEncoder(&gotBuf).Encode(v))
			require.Equal(t, wantBuf.String(), gotBuf.String())

			for _, in := range []string{`{}`, `{"x":1,"n":2,"N":3,"Y":4}`, `null`} {
				wantV, gotV := reflect.New(typ), reflect.New(typ)
				wantErr := stdjson.Unmarshal([]byte(in), wantV.Interface())
				gotErr := jsoncolor.Unmarshal([]byte(in), gotV.Interface())
				requireSameError(t, wantErr, gotErr)
				require.Equal(t, wantV.Elem().Interface(), gotV.Elem().Interface(), "decoding %s", in)
			}
		})
	}
}

// TestMarshal_FormatOptionNestedMatchesStdlib checks a struct with a
// format option reached through other values, including one whose
// pointer-receiver MarshalJSON is used only where it is addressable. The
// error is the same, including where it is: Struct, Field and Offset.
func TestMarshal_FormatOptionNestedMatchesStdlib(t *testing.T) {
	type holder struct {
		A int
		B fmtPlain
		C int
	}
	type omitted struct {
		P *fmtPlain `json:",omitempty"`
	}
	for _, v := range []any{
		holder{A: 1, C: 3}, []fmtPlain{{}}, map[string]fmtPlain{"a": {}}, any(fmtPlain{}),
		&fmtPlain{}, (*fmtPlain)(nil), omitted{},
		fmtPtrMethod{}, &fmtPtrMethod{}, []fmtPtrMethod{{}}, map[string]fmtPtrMethod{"a": {}},
		// A struct map key is written with the struct's encoder, even if
		// it has MarshalJSON, unless it has a text method.
		map[fmtPlain]int{{}: 1}, map[*fmtPlain]int{{}: 1}, map[*fmtPlain]int{nil: 1},
		map[any]int{fmtPlain{}: 1}, map[fmtMethods]int{{}: 1}, map[fmtPtrMethod]int{{}: 1},
		map[[1]fmtPlain]int{{}: 1}, map[fmtOuter]int{{}: 1}, map[fmtPlain]int{},
	} {
		want, wantErr := stdjson.Marshal(v)
		got, gotErr := jsoncolor.Marshal(v)
		requireSameError(t, wantErr, gotErr)
		require.Equal(t, string(want), string(got), "%T", v)
	}

	// Decoding stops at the struct, in both: C is left unset.
	in := `{"A":1,"B":{"x":5},"C":3}`
	var want, got holder
	wantErr := stdjson.Unmarshal([]byte(in), &want)
	gotErr := jsoncolor.Unmarshal([]byte(in), &got)
	require.Equal(t, want, got)
	var wantTE, gotTE *stdjson.UnmarshalTypeError
	require.ErrorAs(t, wantErr, &wantTE)
	require.ErrorAs(t, gotErr, &gotTE)
	require.Equal(t, wantErr.Error(), gotErr.Error())
	require.Equal(t, wantTE.Value, gotTE.Value)
	require.Equal(t, wantTE.Type, gotTE.Type)
	require.Equal(t, wantTE.Offset, gotTE.Offset)
	require.Equal(t, wantTE.Struct, gotTE.Struct)
	require.Equal(t, wantTE.Field, gotTE.Field)
	require.Equal(t, wantTE.Err.Error(), gotTE.Err.Error())

	var o omitted
	require.NoError(t, jsoncolor.Unmarshal([]byte(`{"P":null}`), &o))
	require.Error(t, jsoncolor.Unmarshal([]byte(`{"P":{}}`), &o))
}

// requireSameError checks that got is nil exactly when want is, and
// otherwise of the same type, with the same message and, for an
// UnmarshalTypeError, the same Value, Type and Err.
func requireSameError(t *testing.T, want, got error) {
	t.Helper()
	if want == nil {
		require.NoError(t, got)
		return
	}
	require.Error(t, got, "encoding/json: %v", want)
	require.IsType(t, want, got)
	require.Equal(t, want.Error(), got.Error())
	var wantTE, gotTE *stdjson.UnmarshalTypeError
	if errors.As(want, &wantTE) && errors.As(got, &gotTE) {
		require.Equal(t, wantTE.Value, gotTE.Value)
		require.Equal(t, wantTE.Type, gotTE.Type)
		require.Equal(t, wantTE.Err == nil, gotTE.Err == nil, "Err")
		if wantTE.Err != nil {
			require.Equal(t, wantTE.Err.Error(), gotTE.Err.Error())
		}
	}
}

// These tests compare with encoding/json as backed by json/v2, the Go 1.27
// default that jsoncolor tracks; with GOEXPERIMENT=nojsonv2 it differs. The
// omitzero tests that don't compare are in tags_test.go.

// zP reports zero through a value-receiver IsZero: it is zero when Scale is
// nil, even if other fields are set. This is the shape from issue #88.
type zP struct {
	Scale *int64 `json:"scale,omitempty"`
	Name  string `json:"name,omitempty"`
}

func (p zP) IsZero() bool { return p.Scale == nil }

// zIface is an interface type that includes IsZero.
type zIface interface{ IsZero() bool }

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

// The tag parsing these tests compare with encoding/json is json/v2's,
// which encoding/json uses only with the jsonv2 experiment.

// TestMarshal_TagsMatchStdlib verifies that struct tags are parsed as in
// encoding/json: which name a field gets, whether it is ignored, and which
// options apply, for names with any characters and malformed tags.
func TestMarshal_TagsMatchStdlib(t *testing.T) {
	for _, tag := range []string{
		`json:"💥"`, `json:"x y"`, `json:"a-b'c"`, `json:"'x'"`, `json:"a\\b"`, "json:\"\xff\"",
		`json:"<b>"`, `json:"é,omitempty"`, `json:"x,omitempty "`, `json:"x, omitempty"`,
		`json:"x,omitEmpty"`, `json:"x,string,omitempty"`, `json:"-"`, `json:"-,"`, `json:"-,omitempty"`,
		`json:",omitempty"`, `json:"x,,omitempty"`, `json:"x,case:ignore,omitempty"`,
		`json:"x,case:,omitempty"`, `json:"x,case,omitempty"`, `json:"x,'omitempty'"`,
		`json:"x;omitempty"`, `json:"x omitempty"`, `json:"a\"b,omitempty"`, `json:"_a\\b,omitempty"`,
		`json:"1a\\b,omitempty"`, "json:\"x`y\"", `json:""`, `json:","`, `json:"x,"`,
		`json:"x,case:strict"`, `json:"x,case:ignore"`, `json:"x,case:strict,case:ignore"`,
		`json:"x,case:Strict"`, `json:",case:strict"`, `json:"x,case:'strict'"`,
		`json:",omitempty,embed"`, `json:",string,embed"`, `json:",embed,omitempty"`, `json:",embed"`,
		`json:"x,omitempty,embed"`, `json:",case:strict,embed"`, `json:",format:x,embed"`,
		`json:"x,format:x"`, `json:"x,format:"`, `json:"x,format"`, `json:"x,format:''"`,
		`json:"x,format:'a,b',omitempty"`, `json:"x,format:'a"`, `json:"x,format:1"`,
		`json:"x,format:x,format:"`, `json:"x,Format:x"`, `json:"-,format:x"`, `json:"x,format:x,embed"`,
	} {
		t.Run(tag, func(t *testing.T) {
			typ := reflect.StructOf([]reflect.StructField{
				{Name: "X", Type: reflect.TypeFor[int](), Tag: reflect.StructTag(tag)},
				{Name: "Y", Type: reflect.TypeFor[int]()},
			})
			for _, x := range []int64{0, 7} {
				v := reflect.New(typ).Elem()
				v.Field(0).SetInt(x)
				v.Field(1).SetInt(2)
				requireTagsMatchStdlib(t, v.Interface())
			}
		})
	}
}

// requireTagsMatchStdlib checks that jsoncolor encodes v as encoding/json
// does, and decodes that output, and the output with its member names in
// upper and in lower case, into the same fields. If encoding/json fails, as
// it does for a format option (#104), jsoncolor must fail the same way, in
// both directions.
func requireTagsMatchStdlib(t *testing.T, v any) {
	t.Helper()
	typ := reflect.TypeOf(v)
	want, wantErr := stdjson.Marshal(v)
	got, gotErr := jsoncolor.Marshal(v)
	requireSameError(t, wantErr, gotErr)
	if wantErr != nil {
		require.ErrorContains(t, wantErr, "unsupported `format` tag option")
		wantV, gotV := reflect.New(typ), reflect.New(typ)
		requireSameError(t, stdjson.Unmarshal([]byte(`{}`), wantV.Interface()), jsoncolor.Unmarshal([]byte(`{}`), gotV.Interface()))
		return
	}
	require.Equal(t, string(want), string(got), "%T", v)

	for _, in := range [][]byte{want, withNamesCase(t, want, strings.ToUpper), withNamesCase(t, want, strings.ToLower)} {
		wantV, gotV := reflect.New(typ), reflect.New(typ)
		wantErr := stdjson.Unmarshal(in, wantV.Interface())
		gotErr := jsoncolor.Unmarshal(in, gotV.Interface())
		require.Equal(t, wantErr == nil, gotErr == nil, "decoding %s: %v, encoding/json: %v", in, gotErr, wantErr)
		require.Equal(t, wantV.Elem().Interface(), gotV.Elem().Interface(), "decoding %s", in)
	}
}

// withNamesCase returns the JSON object doc with each member name changed
// by toCase and encoded again, so that escapes in it stay valid.
func withNamesCase(t *testing.T, doc []byte, toCase func(string) string) []byte {
	t.Helper()
	dec := stdjson.NewDecoder(bytes.NewReader(doc))
	_, err := dec.Token() // {
	require.NoError(t, err)
	out := []byte{'{'}
	for dec.More() {
		name, err := dec.Token()
		require.NoError(t, err)
		var value stdjson.RawMessage
		require.NoError(t, dec.Decode(&value))
		if len(out) > 1 {
			out = append(out, ',')
		}
		key, err := stdjson.Marshal(toCase(name.(string)))
		require.NoError(t, err)
		out = append(append(append(out, key...), ':'), value...)
	}
	return append(out, '}')
}

// TestMarshal_RandomTagsMatchStdlib builds struct types whose int fields
// have random json tags, from pieces of names and options, and checks
// that jsoncolor encodes and decodes them as encoding/json does.
func TestMarshal_RandomTagsMatchStdlib(t *testing.T) {
	pieces := []string{
		"x", "X", "Y", "a", "é", "💥", "\xff", " ", "-", "_", "1", ",", ",", ",",
		"\\", "'", `"`, "`", ":", "omitempty", "omitzero", "string", "case", "ignore",
		"format", "embed", "OmitEmpty", "strict", "case:strict", "case:ignore",
		"format:x", "format:'a,b'", "format:''",
	}
	rng := rand.New(rand.NewPCG(5, 6))
	for i := range 5000 {
		n := 1 + rng.IntN(3)
		fields := make([]reflect.StructField, n)
		for j := range fields {
			var b strings.Builder
			for range rng.IntN(6) {
				b.WriteString(pieces[rng.IntN(len(pieces))])
			}
			fields[j] = reflect.StructField{
				Name: "F" + strconv.Itoa(j),
				Type: reflect.TypeFor[int](),
				Tag:  reflect.StructTag(`json:` + strconv.Quote(b.String())),
			}
		}
		v := reflect.New(reflect.StructOf(fields)).Elem()
		for j := range n {
			v.Field(j).SetInt(int64(rng.IntN(2) * (j + 1)))
		}
		if !t.Run(strconv.Itoa(i), func(t *testing.T) { requireTagsMatchStdlib(t, v.Interface()) }) {
			t.Logf("type: %v", v.Type())
			break
		}
	}
}

// Types whose fields match a member only in another case.
type (
	cDeep struct {
		A int `json:"abc"`
	}
	// cFold has two fields matching "aBc" in another case: B, less deep,
	// is chosen though A is declared first.
	cFold struct {
		cDeep
		B int `json:"ABC"`
	}
	cLongS struct {
		X int `json:"ſ"`
	}
	cKelvin struct {
		X int `json:"\u212a"`
	}
	cAccent struct {
		A int `json:"És"`
		B int `json:"Kö"`
	}
	cDelim struct {
		A int `json:"a_b"`
		B int `json:"ab"`
	}
	cStrictFirst struct {
		A int `json:"x,case:strict"`
		B int `json:"X2"`
		C int `json:"X"`
	}
)

// TestUnmarshal_CaseInsensitiveMatchesStdlib verifies that a member whose
// name matches no field exactly is decoded into the field encoding/json
// chooses: the first, in breadth-first order, whose name matches it under
// strings.EqualFold, and is not case:strict.
func TestUnmarshal_CaseInsensitiveMatchesStdlib(t *testing.T) {
	for _, tc := range []struct {
		v  any
		in string
	}{
		{&cFold{}, `{"aBc":5}`},
		{&cFold{}, `{"abc":5,"ABC":6}`},
		{&cLongS{}, `{"s":1}`},
		{&cLongS{}, `{"S":1}`},
		{&cKelvin{}, `{"k":1}`},
		{&cKelvin{}, `{"K":1}`},
		{&cAccent{}, `{"és":1,"kö":2}`},
		{&cAccent{}, `{"ÉS":1,"KÖ":2}`},
		{&cAccent{}, `{"éſ":1}`},
		{&cDelim{}, `{"A_B":1,"AB":2}`},
		{&cDelim{}, `{"a-b":1}`},
		{&cStrictFirst{}, `{"x":1}`},
		{&cStrictFirst{}, `{"X":1}`},
	} {
		t.Run(tc.in, func(t *testing.T) {
			typ := reflect.TypeOf(tc.v).Elem()
			want, got := reflect.New(typ), reflect.New(typ)
			require.NoError(t, stdjson.Unmarshal([]byte(tc.in), want.Interface()))
			require.NoError(t, jsoncolor.Unmarshal([]byte(tc.in), got.Interface()))
			require.Equal(t, want.Elem().Interface(), got.Elem().Interface())
		})
	}
}

// TestMarshal_EmbedOptionEmptyAddsNothing verifies that an empty field
// tagged `,omitempty,embed` adds nothing, as in encoding/json: a struct is
// inlined, and a map or RawMessage is a catch-all, which adds no members
// when empty (#103).
func TestMarshal_EmbedOptionEmptyAddsNothing(t *testing.T) {
	type inner struct{ A int }
	for _, v := range []any{
		struct {
			M map[string]int `json:",omitempty,embed"`
		}{},
		struct {
			M map[string]int `json:",omitempty,embed"`
		}{map[string]int{}},
		struct {
			P *inner `json:",omitempty,embed"`
		}{},
		struct {
			R stdjson.RawMessage `json:",omitempty,embed"`
		}{},
	} {
		want, err := stdjson.Marshal(v)
		require.NoError(t, err)
		got, err := jsoncolor.Marshal(v)
		require.NoError(t, err)
		require.Equal(t, string(want), string(got), "%T", v)
	}
}

// stringOptionInputs are JSON values for a struct field with the string
// option: values of each kind, and strings holding numbers in and out of
// Go's and JSON's syntax, bools, null, JSON strings, and broken ones.
var stringOptionInputs = []string{
	"null",
	"12",
	"0.0",
	"true",
	"{}",
	"[]",
	"\"12\"",
	"\"-12\"",
	"\"+12\"",
	"\"+0\"",
	"\"012\"",
	"\"0\"",
	"\"-0\"",
	"\"1.5\"",
	"\"1e2\"",
	"\"-0.0\"",
	"\"0x10\"",
	"\"0x1p3\"",
	"\"1_000\"",
	"\"300\"",
	"\"-1\"",
	"\"9223372036854775808\"",
	"\"127\"",
	"\"-128\"",
	"\"128\"",
	"\"256\"",
	"\"65536\"",
	"\"2147483648\"",
	"\"-2147483649\"",
	"\"4294967296\"",
	"\"-9223372036854775809\"",
	"\"18446744073709551615\"",
	"\"18446744073709551616\"",
	"\"999999999999999999\"",
	"\"1000000000000000000\"",
	"\"-0001\"",
	"\"1.5e400\"",
	"\"1e400\"",
	"\"NaN\"",
	"\"Inf\"",
	"\"-Infinity\"",
	"\" 12\"",
	"\"12 \"",
	"\"\\t1\"",
	"\"1\\n\"",
	"\"\"",
	"\"null\"",
	"\"\\u006eull\"",
	"\"true\"",
	"\"false\"",
	"\"abc\"",
	"\"{}\"",
	"\"[]\"",
	"\"\\u0031\\u0032\"",
	"\"\xbf\"",
	"\"\\\"abc\\\"\"",
	"\"\\\"\\\"\"",
	"\"\\\"12\"",
	"\"\\\"a\\\"b\"",
	"\"\\\"a\\\" \"",
	"\"\\\"\\\\q\\\"\"",
	"\"\\\"\\\\u12\\\"\"",
	"\"\\\"a\\tb\\\"\"",
	"\"\\\"\\\\u00e9\\\"\"",
	"\"\\\"\\\\ud800\\\\udc00\\\"\"",
	"\"\\\"\\\\ud800\\\"\"",
	"\"\\\"\\\\ud800\\\\u0041\\\"\"",
	"\"\\\"null\\\"\"",
}

// TestUnmarshal_StringOptionMatchesStdlib decodes stringOptionInputs into
// struct fields of each kind the string option applies to, as values and
// as pointers, nil and not, starting from a value other than zero. It
// requires the value and error encoding/json gives (#90): the same value
// left in the field, the same error type, and for an *UnmarshalTypeError
// the same Value, Type and Err. Its Field and Struct aren't compared:
// jsoncolor names them differently for every error from a struct field.
//
// A **int field isn't included: the option doesn't apply to it, in
// encoding/json or jsoncolor, which decode null into it differently.
func TestUnmarshal_StringOptionMatchesStdlib(t *testing.T) {
	type (
		myInt int
		myStr string
	)
	ip := func(v int) *int { return &v }
	dests := []struct {
		name string
		mk   func() any
	}{
		{"int", func() any {
			return &struct {
				X int `json:",string"`
			}{7}
		}},
		{"int8", func() any {
			return &struct {
				X int8 `json:",string"`
			}{7}
		}},
		{"int16", func() any {
			return &struct {
				X int16 `json:",string"`
			}{7}
		}},
		{"int32", func() any {
			return &struct {
				X int32 `json:",string"`
			}{7}
		}},
		{"int64", func() any {
			return &struct {
				X int64 `json:",string"`
			}{7}
		}},
		{"uint", func() any {
			return &struct {
				X uint `json:",string"`
			}{7}
		}},
		{"uint8", func() any {
			return &struct {
				X uint8 `json:",string"`
			}{7}
		}},
		{"uint16", func() any {
			return &struct {
				X uint16 `json:",string"`
			}{7}
		}},
		{"uint32", func() any {
			return &struct {
				X uint32 `json:",string"`
			}{7}
		}},
		{"uint64", func() any {
			return &struct {
				X uint64 `json:",string"`
			}{7}
		}},
		{"uintptr", func() any {
			return &struct {
				X uintptr `json:",string"`
			}{7}
		}},
		{"float64", func() any {
			return &struct {
				X float64 `json:",string"`
			}{7.5}
		}},
		{"float32", func() any {
			return &struct {
				X float32 `json:",string"`
			}{7.5}
		}},
		{"bool", func() any {
			return &struct {
				X bool `json:",string"`
			}{true}
		}},
		{"string", func() any {
			return &struct {
				X string `json:",string"`
			}{"orig"}
		}},
		{"named-int", func() any {
			return &struct {
				X myInt `json:",string"`
			}{7}
		}},
		{"named-string", func() any {
			return &struct {
				X myStr `json:",string"`
			}{"orig"}
		}},
		{"int-pointer", func() any {
			return &struct {
				X *int `json:",string"`
			}{ip(7)}
		}},
		{"int-pointer-nil", func() any {
			return &struct {
				X *int `json:",string"`
			}{}
		}},
		{"named-int-pointer-nil", func() any {
			return &struct {
				X *myInt `json:",string"`
			}{}
		}},
		{"uint-pointer", func() any {
			u := uint(7)
			return &struct {
				X *uint `json:",string"`
			}{&u}
		}},
		{"float64-pointer", func() any {
			f := 7.5
			return &struct {
				X *float64 `json:",string"`
			}{&f}
		}},
		{"bool-pointer", func() any {
			b := true
			return &struct {
				X *bool `json:",string"`
			}{&b}
		}},
		{"string-pointer", func() any {
			s := "orig"
			return &struct {
				X *string `json:",string"`
			}{&s}
		}},
		{"string-pointer-nil", func() any {
			return &struct {
				X *string `json:",string"`
			}{}
		}},
	}
	for _, dst := range dests {
		for _, in := range stringOptionInputs {
			t.Run(dst.name+"/"+in, func(t *testing.T) {
				doc := []byte(`{"X":` + in + `}`)
				want, got := dst.mk(), dst.mk()
				wantErr := stdjson.Unmarshal(doc, want)
				gotErr := jsoncolor.Unmarshal(doc, got)
				require.Equal(t, showField(want), showField(got), "value")
				requireSameStringOptionError(t, wantErr, gotErr)
			})
		}
	}
}

// showField formats the field X of the struct v points to, following
// pointers, so that NaN compares equal to itself.
func showField(v any) string {
	x := reflect.ValueOf(v).Elem().FieldByName("X")
	var s string
	for x.Kind() == reflect.Pointer {
		if x.IsNil() {
			return s + "nil"
		}
		s += "&"
		x = x.Elem()
	}
	return s + fmt.Sprintf("%#v", x.Interface())
}

// requireSameStringOptionError requires got to be the error want is, as
// TestUnmarshal_StringOptionMatchesStdlib describes.
func requireSameStringOptionError(t *testing.T, want, got error) {
	t.Helper()
	if want == nil {
		require.NoError(t, got)
		return
	}
	require.Error(t, got, "encoding/json: %v", want)
	require.IsType(t, want, got)
	var wantTE, gotTE *stdjson.UnmarshalTypeError
	require.True(t, errors.As(want, &wantTE), "encoding/json: %v", want)
	require.ErrorAs(t, got, &gotTE)
	require.Equal(t, wantTE.Value, gotTE.Value, "Value")
	require.Equal(t, wantTE.Type, gotTE.Type, "Type")
	require.Equal(t, wantTE.Err == nil, gotTE.Err == nil, "Err: %v", wantTE.Err)
	if wantTE.Err != nil {
		require.IsType(t, wantTE.Err, gotTE.Err)
		require.Equal(t, wantTE.Err.Error(), gotTE.Err.Error(), "Err")
	}
	require.Equal(t, errors.Is(want, strconv.ErrSyntax), errors.Is(got, strconv.ErrSyntax), "strconv.ErrSyntax")
}
