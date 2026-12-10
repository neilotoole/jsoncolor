//go:build goexperiment.jsonv2

package jsoncolor_test

// These tests compare which struct fields jsoncolor encodes and decodes,
// among fields promoted from embedded structs, with encoding/json.

import (
	stdjson "encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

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
