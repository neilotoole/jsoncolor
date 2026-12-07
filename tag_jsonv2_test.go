//go:build goexperiment.jsonv2

package jsoncolor_test

// The tag parsing these tests compare with encoding/json is json/v2's,
// which encoding/json uses only with the jsonv2 experiment.

import (
	"bytes"
	stdjson "encoding/json"
	"math/rand/v2"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neilotoole/jsoncolor"
)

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
