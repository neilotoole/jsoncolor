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
// does, unless encoding/json fails, and decodes that output, and if it is
// ASCII, the output in upper and in lower case, into the same fields.
func requireTagsMatchStdlib(t *testing.T, v any) {
	t.Helper()
	want, err := stdjson.Marshal(v)
	if err != nil {
		return // a format option, which jsoncolor does not reject (#104)
	}
	got, err := jsoncolor.Marshal(v)
	require.NoError(t, err)
	require.Equal(t, string(want), string(got), "%T", v)

	typ := reflect.TypeOf(v)
	ins := [][]byte{want}
	if isASCII(want) {
		// Names with other characters are matched in another case
		// differently by encoding/json, which is a decoder gap (#90).
		ins = append(ins, bytes.ToUpper(want), bytes.ToLower(want))
	}
	for _, in := range ins {
		wantV, gotV := reflect.New(typ), reflect.New(typ)
		wantErr := stdjson.Unmarshal(in, wantV.Interface())
		gotErr := jsoncolor.Unmarshal(in, gotV.Interface())
		require.Equal(t, wantErr == nil, gotErr == nil, "decoding %s: %v, encoding/json: %v", in, gotErr, wantErr)
		require.Equal(t, wantV.Elem().Interface(), gotV.Elem().Interface(), "decoding %s", in)
	}
}

func isASCII(b []byte) bool {
	for _, c := range b {
		if c >= 0x80 {
			return false
		}
	}
	return true
}

// TestMarshal_RandomTagsMatchStdlib builds struct types whose int fields
// have random json tags, from pieces of names and options, and checks
// that jsoncolor encodes and decodes them as encoding/json does.
func TestMarshal_RandomTagsMatchStdlib(t *testing.T) {
	pieces := []string{
		"x", "X", "Y", "a", "é", "💥", "\xff", " ", "-", "_", "1", ",", ",", ",",
		"\\", "'", `"`, "`", ":", "omitempty", "omitzero", "string", "case", "ignore",
		"format", "embed", "OmitEmpty", "strict", "case:strict", "case:ignore",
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
