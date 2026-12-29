package json_test

import (
	"bytes"
	stdjson "encoding/json"
	"encoding/json/jsontext"
	stdjson2 "encoding/json/v2"
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"time"

	jsoncolor2 "github.com/neilotoole/jsoncolor/v2"
)

// TestDifferentialStructs compares Marshal and MarshalWrite with stdlib for
// random struct types: fields of many kinds, empty or not, with random
// omitempty, omitzero, string and format options, nested, embedded, behind
// pointers and interfaces, and with embedded fallbacks. A marshal function
// that matches every type makes stdlib marshal an empty omitempty field
// that it would otherwise skip unseen, so the type colors must not change
// what stdlib writes or reports.
func TestDifferentialStructs(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	optSets := []struct {
		name string
		opts []jsoncolor2.Options
	}{
		{"v2", nil},
		{"v1", []jsoncolor2.Options{stdjson.DefaultOptionsV1()}},
		{"legacy string", []jsoncolor2.Options{stdjson.StringifyWithLegacySemantics(true)}},
		{"legacy omitempty", []jsoncolor2.Options{stdjson.OmitEmptyWithLegacySemantics(true)}},
		{"format", []jsoncolor2.Options{enableFormatTags{}}},
		{"format and legacy string", []jsoncolor2.Options{enableFormatTags{}, stdjson.StringifyWithLegacySemantics(true)}},
		{"stringify numbers", []jsoncolor2.Options{jsoncolor2.StringifyNumbers(true)}},
		{"duplicate names", []jsoncolor2.Options{jsontext.AllowDuplicateNames(true)}},
		{"indent", []jsoncolor2.Options{jsontext.WithIndent("  ")}},
		// A caller's marshaler encodes some values. (One that declined an
		// empty omitempty field with the string or format option would
		// make stdlib marshal the field, a known difference.)
		{"caller", []jsoncolor2.Options{jsoncolor2.WithMarshalers(jsoncolor2.MarshalToFunc(
			func(enc *jsontext.Encoder, v int) error { return enc.WriteToken(jsontext.Int(int64(v) + 1)) }))}},
		{"caller and duplicate names", []jsoncolor2.Options{jsontext.AllowDuplicateNames(true), jsoncolor2.WithMarshalers(jsoncolor2.MarshalToFunc(
			func(enc *jsontext.Encoder, v string) error { return enc.WriteToken(jsontext.String(v + "!")) }))}},
	}
	palette := jsoncolor2.DefaultPalette()
	n := 2000
	if testing.Short() {
		n = 200
	}
	for i := range n {
		v := randomStruct(r, 0)
		for _, set := range optSets {
			opts := append([]jsoncolor2.Options{jsoncolor2.Deterministic(true)}, set.opts...)
			want, wantErr := stdjson2.Marshal(v.Interface(), opts...)
			got, gotErr := jsoncolor2.Marshal(v.Interface(), append(opts, palette)...)
			var buf bytes.Buffer
			writeErr := jsoncolor2.MarshalWrite(&buf, v.Interface(), append(opts, palette)...)
			if fmt.Sprint(gotErr) != fmt.Sprint(wantErr) || fmt.Sprint(writeErr) != fmt.Sprint(wantErr) {
				t.Fatalf("case %d, %s: %s\nerror = %v\nMarshalWrite error = %v\nstdlib error = %v", i, set.name, v.Type(), gotErr, writeErr, wantErr)
			}
			if wantErr != nil {
				continue
			}
			if stripped := ansi.ReplaceAll(got, nil); !bytes.Equal(stripped, want) {
				t.Fatalf("case %d, %s: %s\nMarshal = %s\n stdlib = %s", i, set.name, v.Type(), stripped, want)
			}
			if !bytes.Equal(buf.Bytes(), got) {
				t.Fatalf("case %d, %s: MarshalWrite = %q, Marshal = %q", i, set.name, buf.Bytes(), got)
			}
		}
	}
}

var leafTypes = []reflect.Type{
	reflect.TypeFor[string](),
	reflect.TypeFor[int](),
	reflect.TypeFor[*int](),
	reflect.TypeFor[bool](),
	reflect.TypeFor[float64](),
	reflect.TypeFor[[]int](),
	reflect.TypeFor[[]byte](),
	reflect.TypeFor[[0]int](),
	reflect.TypeFor[[2]byte](),
	reflect.TypeFor[map[string]int](),
	reflect.TypeFor[any](),
	reflect.TypeFor[time.Time](),
	reflect.TypeFor[stdjson.Number](),
	reflect.TypeFor[namedBytes](),
	reflect.TypeFor[emptyText](),
	reflect.TypeFor[jsontext.Value](),
}

var tagOptions = []string{"omitempty", "omitzero", "string", "format:base64", "format:emitnull", "format:foo"}

// randomStruct returns a value of a new struct type.
func randomStruct(r *rand.Rand, depth int) reflect.Value {
	var fields []reflect.StructField
	var values []func(reflect.Value)
	names := []string{"a", "b", "c", "x"}
	var hasFallback bool
	for i := range 1 + r.IntN(4) {
		name := fmt.Sprintf("F%d", i)
		switch k := r.IntN(10); {
		case k == 0 && depth < 2:
			// An embedded struct, whose fields join this one's.
			inner := randomStruct(r, depth+1)
			fields = append(fields, reflect.StructField{Name: "E" + name, Type: inner.Type(), Anonymous: false, Tag: `json:",embed"`})
			values = append(values, func(f reflect.Value) { f.Set(inner) })
		case k == 1 && depth < 2:
			inner := randomStruct(r, depth+1)
			typ := inner.Type()
			var set func(reflect.Value)
			switch r.IntN(3) {
			case 0:
				set = func(f reflect.Value) { f.Set(inner) }
			case 1:
				typ = reflect.PointerTo(typ)
				set = func(f reflect.Value) { f.Set(inner.Addr()) }
			default:
				typ = reflect.TypeFor[any]()
				set = func(f reflect.Value) { f.Set(inner) }
			}
			fields = append(fields, reflect.StructField{Name: name, Type: typ, Tag: reflect.StructTag(randomTag(r, names))})
			values = append(values, set)
		case k == 2 && depth == 0 && !hasFallback:
			// An embedded fallback.
			hasFallback = true
			typ := []reflect.Type{reflect.TypeFor[map[string]string](), reflect.TypeFor[map[string]any](), reflect.TypeFor[jsontext.Value]()}[r.IntN(3)]
			fields = append(fields, reflect.StructField{Name: "Fallback", Type: typ, Tag: `json:",embed"`})
			values = append(values, func(f reflect.Value) {
				key := names[r.IntN(len(names))]
				switch f.Interface().(type) {
				case map[string]string:
					f.Set(reflect.ValueOf(map[string]string{key: []string{"", "s"}[r.IntN(2)]}))
				case map[string]any:
					f.Set(reflect.ValueOf(map[string]any{key: []any{"", 1, nil, []int{}}[r.IntN(4)]}))
				default:
					f.Set(reflect.ValueOf(jsontext.Value(`{"` + key + `":""}`)))
				}
			})
		default:
			typ := leafTypes[r.IntN(len(leafTypes))]
			fields = append(fields, reflect.StructField{Name: name, Type: typ, Tag: reflect.StructTag(randomTag(r, names))})
			values = append(values, func(f reflect.Value) {
				if r.IntN(2) == 0 {
					return // empty
				}
				setLeaf(f)
			})
		}
	}
	v := reflect.New(reflect.StructOf(fields)).Elem()
	for i, set := range values {
		set(v.Field(i))
	}
	return v
}

func randomTag(r *rand.Rand, names []string) string {
	var parts []string
	if r.IntN(2) == 0 {
		parts = append(parts, names[r.IntN(len(names))])
	} else {
		parts = append(parts, "")
	}
	var format string
	for _, opt := range tagOptions {
		if r.IntN(3) == 0 {
			if strings.HasPrefix(opt, "format:") {
				format = opt
			} else {
				parts = append(parts, opt)
			}
		}
	}
	if format != "" {
		parts = append(parts, format) // last, as stdlib requires
	}
	return `json:"` + strings.Join(parts, ",") + `"`
}

func setLeaf(f reflect.Value) {
	switch p := f.Addr().Interface().(type) {
	case *string:
		*p = "s"
	case *int:
		*p = 7
	case **int:
		n := 8
		*p = &n
	case *bool:
		*p = true
	case *float64:
		*p = 1.5
	case *[]int:
		*p = []int{1}
	case *[]byte:
		*p = []byte("hi")
	case *[2]byte:
		*p = [2]byte{1, 2}
	case *map[string]int:
		*p = map[string]int{"k": 1}
	case *any:
		*p = []any{"s", 2}[len(f.Type().Name())%2]
	case *time.Time:
		*p = time.Unix(1, 0).UTC()
	case *stdjson.Number:
		*p = "12"
	case *namedBytes:
		*p = namedBytes("nb")
	case *jsontext.Value:
		*p = jsontext.Value(`{"k":"v"}`)
	}
}
