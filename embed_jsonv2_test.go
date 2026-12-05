//go:build goexperiment.jsonv2

package jsoncolor_test

// These tests compare which struct fields jsoncolor encodes and decodes,
// among fields promoted from embedded structs, with encoding/json.

import (
	stdjson "encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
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
